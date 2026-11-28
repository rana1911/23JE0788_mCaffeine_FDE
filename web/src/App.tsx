import { useEffect, useState } from "react";
import { ApiError, getHealth } from "./api/client";

type State =
  | { kind: "loading" }
  | { kind: "ok" }
  | { kind: "down"; message: string };

// Placeholder shell: login, PO list, editor and review queue replace this in
// later steps. For now it confirms the frontend is served and can reach the API.
export default function App() {
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    getHealth()
      .then(() => setState({ kind: "ok" }))
      .catch((e: unknown) =>
        setState({ kind: "down", message: e instanceof ApiError ? e.message : "Unknown error" }),
      );
  }, []);

  return (
    <div className="shell">
      <header className="topbar">
        <span className="brand">PO Manager</span>
      </header>
      <main className="content">
        <h1>Purchase Order Management</h1>
        <p className="muted">Upload, validate and approve purchase orders.</p>
        <div className={`status status-${state.kind}`} role="status">
          {state.kind === "loading" && "Checking service…"}
          {state.kind === "ok" && "Service healthy — database connected."}
          {state.kind === "down" && `Service unavailable: ${state.message}`}
        </div>
      </main>
    </div>
  );
}
