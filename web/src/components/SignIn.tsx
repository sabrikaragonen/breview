import { useState, type FormEvent } from "react";

interface Props {
  /** the token in use was refused during this visit */
  rejected: boolean;
  /** resolves once signed in (this screen then goes away); rejects with the message to show */
  onSubmit: (token: string) => Promise<void>;
}

export function SignIn({ rejected, onSubmit }: Props) {
  const [token, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const value = token.trim();
    if (!value || busy) return;
    // anything else cannot go into an HTTP header, and the browser's error for it may quote the value
    if (!/^[\x21-\x7e]+$/.test(value)) return setError("That does not look like a GitHub token.");
    setBusy(true);
    setError("");
    try {
      await onSubmit(value);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  };

  return (
    <main className="signin">
      <div className="signin-card">
        <img src="./bear.svg" alt="" width={48} height={48} />
        <h1>Sign in to breview</h1>
        <p className="muted">Review pull requests on Bruin data pipelines. Use a GitHub personal access token to see your repositories.</p>
        {rejected && !error && !busy && (
          <p className="signin-note" role="status">
            Your token was rejected or expired. Enter a new one to continue.
          </p>
        )}
        <form onSubmit={(e) => void submit(e)}>
          <label htmlFor="signin-token" className="small">
            GitHub token
          </label>
          <div className="signin-row">
            <input
              id="signin-token"
              className="input mono grow"
              type="password"
              value={token}
              onChange={(e) => setValue(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              autoFocus
              aria-describedby={error ? "signin-error" : undefined}
            />
            <button type="submit" className="btn primary" disabled={busy || !token.trim()}>
              {busy ? "Checking…" : "Continue"}
            </button>
          </div>
          {error && (
            <p id="signin-error" className="error small signin-error" role="alert">
              {error}
            </p>
          )}
        </form>
        <section className="signin-help small" aria-label="How to create a token">
          <h2>How to create a token</h2>
          <ul>
            <li>
              <a href="https://github.com/settings/tokens" target="_blank" rel="noopener noreferrer">
                Classic token
              </a>
              : select the <code>repo</code> scope.
            </li>
            <li>
              <a href="https://github.com/settings/personal-access-tokens" target="_blank" rel="noopener noreferrer">
                Fine-grained token
              </a>
              : Contents (read), Pull requests (read and write), Metadata (read), Commit statuses (read).
            </li>
          </ul>
          <p className="muted">
            The token is kept in this browser&apos;s local storage and sent to this server with each request, which uses it to talk to GitHub and does not store it.
          </p>
        </section>
      </div>
    </main>
  );
}
