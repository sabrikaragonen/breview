package auth

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestLocalModeCommandInheritsEnvironment(t *testing.T) {
	cmd, cancel := Command(context.Background(), Gh, "gh", "api", "user")
	defer cancel()
	if cmd.Env != nil {
		t.Errorf("local mode sets an environment: %v", cmd.Env)
	}
}

func TestHostedEnvironments(t *testing.T) {
	t.Setenv("GH_TOKEN", "host-token")
	t.Setenv("GITHUB_TOKEN", "host-token")
	defer EnableHosted(Hosted{Home: "/empty"})()
	ctx := WithCaller(context.Background(), "ghp_caller000000000000", "alice")
	env := func(ctx context.Context, tool Tool) string {
		cmd, cancel := Command(ctx, tool, "x", "arg")
		defer cancel()
		if slices.ContainsFunc(cmd.Args, func(a string) bool { return strings.Contains(a, "ghp_caller") }) {
			t.Errorf("token in argv: %v", cmd.Args)
		}
		return strings.Join(cmd.Env, "\n") + "\n"
	}
	bruin := env(ctx, Bruin)
	for _, bad := range []string{"ghp_caller", "host-token", "extraheader", "GH_TOKEN", basic("ghp_caller000000000000")} {
		if strings.Contains(bruin, bad) {
			t.Errorf("bruin environment contains %q", bad)
		}
	}
	if !strings.Contains(bruin, "HOME="+os.Getenv("HOME")) {
		t.Error("bruin needs its HOME")
	}
	if gh := env(context.Background(), Gh); !strings.Contains(gh, "GH_TOKEN=no-token\n") || strings.Contains(gh, "host-token") {
		t.Errorf("gh without a caller must fail closed: %s", gh)
	}
	if git := env(ctx, Git); strings.Contains(git, "host-token") || !strings.Contains(git, "HOME=/empty\n") {
		t.Errorf("git environment: %s", git)
	}
}

func TestOwnerCarryAndRejection(t *testing.T) {
	ctx := WithCaller(context.Background(), "ghp_caller000000000000", "alice")
	if Owner(ctx) != Hash("ghp_caller000000000000") || Owner(context.Background()) != "" || strings.Contains(Owner(ctx), "ghp_") {
		t.Error("owner must be the token hash")
	}
	carried := Carry(context.Background(), ctx)
	Note(carried, "fatal: not a git repository")
	if Rejected(ctx) {
		t.Error("an unrelated failure is not a rejection")
	}
	Note(carried, "gh: Bad credentials (HTTP 401)")
	if !Rejected(ctx) || Login(carried) != "alice" {
		t.Error("the carried caller is the same one")
	}
}
