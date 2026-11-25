package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Error is a failure to start or look up a summary, with the HTTP status it maps to.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func fail(code int, format string, a ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

const (
	// maxRunning bounds the CLI processes alive at once.
	maxRunning = 3
	// maxFinished bounds the finished jobs kept in memory for polling.
	maxFinished = 64
	// providersTTL is how long the CLI detection is reused.
	providersTTL = time.Minute
)

// Env holds the injectable lookups of a Service.
type Env struct {
	LookPath func(string) (string, error)
	Version  func(ctx context.Context, path string) (string, error)
	Run      Runner
	Now      func() time.Time
	NewID    func() string
	TempDir  func() (string, error) // creates the empty working directory; the caller removes it
}

// DefaultEnv uses the real PATH, processes and clock.
func DefaultEnv() Env {
	return Env{
		LookPath: exec.LookPath,
		Version:  versionOf,
		Run:      ExecRunner,
		Now:      time.Now,
		NewID:    randomHex,
		TempDir:  func() (string, error) { return os.MkdirTemp("", "breview-ai-*") },
	}
}

func randomHex() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// jobKey is what makes two requests the same job.
type jobKey struct {
	repo     string // owner/name, or local/<hash> in local mode
	number   int
	head     string
	scope    string
	node     string
	provider string
}

type job struct {
	id       string
	key      jobKey
	started  time.Time
	state    string
	st       *stream
	result   *model.AISummary
	err      string
	cancel   context.CancelFunc
	finished time.Time
}

// Service runs summary jobs. It is safe for concurrent use.
type Service struct {
	ctx   context.Context
	set   Settings
	env   Env
	cache Cache

	mu    sync.Mutex
	byKey map[jobKey]*job
	byID  map[string]*job

	provMu   sync.Mutex
	provAt   time.Time
	provList model.AIProviders
}

// New creates a Service whose jobs end when ctx does.
func New(ctx context.Context, set Settings, cache Cache, env Env) *Service {
	if set.Timeout <= 0 {
		set.Timeout = DefaultTimeout
	}
	return &Service{ctx: ctx, set: set, env: env, cache: cache, byKey: map[jobKey]*job{}, byID: map[string]*job{}}
}

func (s *Service) command(id string) string {
	if c := s.set.Cmd[id]; c != "" {
		return c
	}
	sp, _ := specOf(id)
	return sp.Command
}

// Providers reports which CLIs are installed (cached for a minute).
func (s *Service) Providers(ctx context.Context) model.AIProviders {
	s.provMu.Lock()
	defer s.provMu.Unlock()
	if !s.provAt.IsZero() && s.env.Now().Sub(s.provAt) < providersTTL {
		return s.provList
	}
	out := model.AIProviders{Providers: []model.AIProvider{}}
	for _, sp := range Specs {
		cmd := s.command(sp.ID)
		p := model.AIProvider{ID: sp.ID, Name: sp.Name, Command: cmd}
		if path, err := s.env.LookPath(cmd); err == nil {
			if v, err := s.env.Version(ctx, path); err == nil {
				p.Available, p.Version = true, v
			}
		}
		out.Providers = append(out.Providers, p)
	}
	out.Default = s.pickDefault(out.Providers)
	s.provList, s.provAt = out, s.env.Now()
	return out
}

func (s *Service) pickDefault(ps []model.AIProvider) string {
	for _, p := range ps {
		if p.Available && p.ID == s.set.Provider {
			return p.ID
		}
	}
	for _, p := range ps {
		if p.Available {
			return p.ID
		}
	}
	return ""
}

// Request identifies the summary asked for.
type Request struct {
	Repo     string // cache identity of the PR (owner/name, or local/<hash>)
	Number   int
	Review   model.Review
	Scope    string
	NodeID   string
	Provider string // "" = the default
	Refresh  bool
}

func (s *Service) resolve(ctx context.Context, r Request) (jobKey, string, error) {
	if r.Scope != model.AIScopePR && r.Scope != model.AIScopeNode {
		return jobKey{}, "", fail(400, "scope must be pr or node")
	}
	if r.Scope == model.AIScopeNode {
		found := false
		for _, n := range r.Review.Nodes {
			if n.ID == r.NodeID {
				found = true
			}
		}
		if !found {
			return jobKey{}, "", fail(400, "unknown nodeId")
		}
	} else if r.NodeID != "" {
		return jobKey{}, "", fail(400, "nodeId is only valid with scope node")
	}
	provs := s.Providers(ctx)
	id := r.Provider
	if id == "" {
		id = provs.Default
	}
	if _, ok := specOf(id); !ok {
		if id == "" {
			return jobKey{}, "", fail(409, "no AI provider is available: install Claude Code (claude) or Codex (codex) and sign in")
		}
		return jobKey{}, "", fail(400, "unknown provider %q", id)
	}
	for _, p := range provs.Providers {
		if p.ID == id && !p.Available {
			return jobKey{}, "", fail(409, "%s is not available: %q was not found on PATH or does not run", p.Name, p.Command)
		}
	}
	return jobKey{repo: r.Repo, number: r.Number, head: r.Review.PR.HeadSha, scope: r.Scope, node: r.NodeID, provider: id}, id, nil
}

// Lookup returns the running job for r, else its cached summary, else state "none". It never starts a run.
func (s *Service) Lookup(ctx context.Context, r Request) (model.AIJob, error) {
	k, _, err := s.resolve(ctx, r)
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Code == 409 { // nothing to run it with: nothing to show either
			return model.AIJob{State: model.AIStateNone, Scope: r.Scope, NodeID: r.NodeID}, nil
		}
		return model.AIJob{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.byKey[k]; j != nil && (j.state == model.AIStateRunning || j.state == model.AIStateDone) {
		return s.view(j), nil
	}
	if sum, ok := s.cache.Load(k); ok {
		sum.Cached = true
		return model.AIJob{State: model.AIStateDone, Provider: k.provider, Scope: k.scope, NodeID: k.node, Result: &sum}, nil
	}
	return model.AIJob{State: model.AIStateNone, Provider: k.provider, Scope: k.scope, NodeID: k.node}, nil
}

// Start starts a run, joins the one already running for the same key, or
// returns the cached summary as a finished job. With Refresh, a finished
// result is recomputed (a running job is still joined).
func (s *Service) Start(ctx context.Context, r Request) (model.AIJob, error) {
	k, provider, err := s.resolve(ctx, r)
	if err != nil {
		return model.AIJob{}, err
	}
	var prompt Prompt
	if r.Scope == model.AIScopePR {
		prompt = BuildPR(r.Review, s.env.NewID(), DefaultLimits)
	} else {
		prompt, err = BuildNode(r.Review, r.NodeID, s.env.NewID(), NodeLimits)
		if err != nil {
			return model.AIJob{}, fail(400, "%v", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.byKey[k]; j != nil {
		if j.state == model.AIStateRunning || (j.state == model.AIStateDone && !r.Refresh) {
			return s.view(j), nil
		}
	}
	if !r.Refresh {
		if sum, ok := s.cache.Load(k); ok {
			sum.Cached = true
			j := &job{id: s.env.NewID(), key: k, started: s.env.Now(), finished: s.env.Now(), state: model.AIStateDone, result: &sum, st: newStream(provider)}
			s.register(j)
			return s.view(j), nil
		}
	}
	running := 0
	for _, j := range s.byID {
		if j.state == model.AIStateRunning {
			running++
		}
	}
	if running >= maxRunning {
		return model.AIJob{}, fail(429, "%d summaries are already running: wait for one to finish or cancel it", running)
	}
	jctx, cancel := context.WithTimeout(s.ctx, s.set.Timeout)
	j := &job{id: s.env.NewID(), key: k, started: s.env.Now(), state: model.AIStateRunning, st: newStream(provider), cancel: cancel}
	s.register(j)
	go s.run(jctx, j, prompt, s.set.Model[provider])
	return s.view(j), nil
}

// register adds j and forgets the oldest finished jobs.
func (s *Service) register(j *job) {
	s.byKey[j.key] = j
	s.byID[j.id] = j
	var finished []*job
	for _, o := range s.byID {
		if o.state != model.AIStateRunning && o != j {
			finished = append(finished, o)
		}
	}
	for len(finished) > maxFinished {
		oldest := 0
		for i, o := range finished {
			if o.finished.Before(finished[oldest].finished) {
				oldest = i
			}
		}
		o := finished[oldest]
		finished = append(finished[:oldest], finished[oldest+1:]...)
		delete(s.byID, o.id)
		if s.byKey[o.key] == o {
			delete(s.byKey, o.key)
		}
	}
}

// Get returns the state of a job by id.
func (s *Service) Get(id string) (model.AIJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.byID[id]
	if j == nil {
		return model.AIJob{}, false
	}
	return s.view(j), true
}

// Cancel stops a running job. It reports whether the job exists.
func (s *Service) Cancel(id string) (model.AIJob, bool) {
	s.mu.Lock()
	j := s.byID[id]
	if j == nil {
		s.mu.Unlock()
		return model.AIJob{}, false
	}
	if j.state == model.AIStateRunning {
		j.state = model.AIStateCancelled
		j.err = "cancelled"
		j.finished = s.env.Now()
		j.cancel()
	}
	v := s.view(j)
	s.mu.Unlock()
	return v, true
}

// view renders j; the caller holds s.mu.
func (s *Service) view(j *job) model.AIJob {
	v := model.AIJob{
		JobID: j.id, State: j.state, Provider: j.key.provider, Scope: j.key.scope, NodeID: j.key.node,
		StartedAt: j.started.UTC().Format(time.RFC3339), Result: j.result, Error: j.err,
	}
	if j.state == model.AIStateRunning {
		v.Partial = PartialText(tail(j.st.Partial(), 60_000))
	}
	return v
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func (s *Service) run(ctx context.Context, j *job, prompt Prompt, mdl string) {
	defer j.cancel()
	dir, err := s.env.TempDir()
	if err != nil {
		s.finish(j, nil, "", "", fmt.Sprintf("could not create a temporary directory: %v", err), nil)
		return
	}
	defer os.RemoveAll(dir)
	spec, _ := specOf(j.key.provider)
	path, err := s.env.LookPath(s.command(j.key.provider))
	if err != nil {
		s.finish(j, nil, "", "", fmt.Sprintf("%s was not found: %v", spec.Name, err), nil)
		return
	}
	inv := Invocation{Path: path, Args: Args(j.key.provider, mdl, dir), Stdin: prompt.Text, Dir: dir}
	stderr, runErr := s.env.Run(ctx, inv, func(line []byte) {
		s.mu.Lock()
		j.st.feed(line)
		s.mu.Unlock()
	})

	s.mu.Lock()
	text, usage, failure := j.st.Final()
	s.mu.Unlock()
	switch {
	case ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		s.finish(j, nil, "", "", fmt.Sprintf("%s did not finish within %s", spec.Name, s.set.Timeout.Round(time.Second)), nil)
	case ctx.Err() != nil:
		s.finish(j, nil, "", "", "cancelled", nil) // a cancel already marked the job; a shutdown lands here
	case failure != "":
		s.finish(j, nil, "", "", fmt.Sprintf("%s reported an error: %s", spec.Name, clip(strings.TrimSpace(failure), 600)), nil)
	case strings.TrimSpace(text) == "":
		msg := fmt.Sprintf("%s returned no answer", spec.Name)
		if runErr != nil {
			msg = fmt.Sprintf("%s failed: %v", spec.Name, runErr)
		}
		if stderr != "" {
			msg += ": " + clip(stderr, 500)
		}
		s.finish(j, nil, "", "", msg, nil)
	default:
		sum := ParseSummary(text, prompt.Valid)
		sum.Omitted = append([]string{}, prompt.Omitted...)
		s.finish(j, &sum, mdl, j.key.provider, "", usage)
	}
}

// finish records the outcome of a run unless it was cancelled meanwhile.
func (s *Service) finish(j *job, sum *model.AISummary, mdl, provider, errMsg string, usage *model.AIUsage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.state != model.AIStateRunning { // cancelled
		return
	}
	j.finished = s.env.Now()
	if sum == nil {
		j.state, j.err = model.AIStateError, errMsg
		return
	}
	sum.Scope, sum.NodeID, sum.Provider, sum.Model = j.key.scope, j.key.node, provider, mdl
	sum.HeadSha = j.key.head
	sum.GeneratedAt = j.finished.UTC().Format(time.RFC3339)
	sum.DurationMs = j.finished.Sub(j.started).Milliseconds()
	sum.Usage = usage
	j.state, j.result = model.AIStateDone, sum
	_ = s.cache.Store(j.key, *sum)
}
