// Thin fetch wrapper. Every request is same-origin and sends cookies; errors
// are normalised into ApiError using the server's {error:{code,message}} shape.

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields?: Record<string, string>,
    public requestId?: string,
  ) {
    super(message);
  }
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  // Required by the server on state-changing requests (CSRF defence).
  headers.set("X-Requested-With", "fetch");

  let res: Response;
  try {
    res = await fetch(path, { ...init, headers, credentials: "same-origin" });
  } catch {
    throw new ApiError(0, "network_error", "Could not reach the server.");
  }

  const body = await res.json().catch(() => null);
  if (!res.ok) {
    const e = body?.error;
    throw new ApiError(
      res.status,
      e?.code ?? "http_error",
      e?.message ?? `Request failed (${res.status})`,
      e?.fields,
      e?.request_id,
    );
  }
  return body as T;
}

export type Health = { status: string; database: string };

export const getHealth = () => apiFetch<Health>("/health");

export type Role = "creator" | "approver";
export type User = { id: string; username: string; display_name: string; roles: Role[] };

const json = (body: unknown): RequestInit => ({
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
});

export const login = (username: string, password: string) =>
  apiFetch<User>("/api/auth/login", json({ username, password }));

export const getMe = () => apiFetch<User>("/api/auth/me");

export async function logout(): Promise<void> {
  await fetch("/api/auth/logout", {
    method: "POST",
    headers: { "X-Requested-With": "fetch" },
    credentials: "same-origin",
  });
}
