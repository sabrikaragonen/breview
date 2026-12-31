import { useHosted } from "./HostedContext";

/** The signed-in GitHub login and "Sign out"; renders nothing in local mode. */
export function Account() {
  const session = useHosted();
  if (!session) return null;
  return (
    <span className="account">
      {session.viewer && (
        <span className="account-login muted small" title={`Signed in to GitHub as ${session.viewer}`}>
          {session.viewer}
        </span>
      )}
      <button type="button" className="link small" onClick={session.signOut}>
        Sign out
      </button>
    </span>
  );
}
