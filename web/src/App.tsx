import { useEffect, useState } from "react";
import { ApiError, User, getMe, logout } from "./api/client";
import Login from "./pages/Login";

type Session = { kind: "loading" } | { kind: "anon" } | { kind: "user"; user: User } | { kind: "error"; message: string };

// Shell: resolves the session from /api/auth/me (the cookie is httpOnly, so
// the server is the only source of truth), then shows login or the app.
// The PO list, editor and review queue are added in later steps.
export default function App() {
  const [session, setSession] = useState<Session>({ kind: "loading" });

  useEffect(() => {
    getMe()
      .then((user) => setSession({ kind: "user", user }))
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 401) setSession({ kind: "anon" });
        else setSession({ kind: "error", message: e instanceof ApiError ? e.message : "Unknown error" });
      });
  }, []);

  async function signOut() {
    await logout();
    setSession({ kind: "anon" });
  }

  return (
    <div className="shell">
      <header className="topbar">
        <span className="brand">PO Manager</span>
        {session.kind === "user" && (
          <span className="who">
            {session.user.display_name}
            <span className="roles">{session.user.roles.join(" · ")}</span>
            <button className="link" onClick={signOut}>Sign out</button>
          </span>
        )}
      </header>
      <main className="content">
        {session.kind === "loading" && <p className="muted">Loading…</p>}
        {session.kind === "error" && <div className="status status-down">{session.message}</div>}
        {session.kind === "anon" && <Login onLogin={(user) => setSession({ kind: "user", user })} />}
        {session.kind === "user" && (
          <>
            <h1>Purchase Orders</h1>
            <p className="muted">Signed in as {session.user.username}. PO features arrive next.</p>
          </>
        )}
      </main>
    </div>
  );
}
