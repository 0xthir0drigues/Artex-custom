const SESSION_MARKER = "artex_authenticated";

export interface CurrentUser {
  id: string;
  name: string;
  username: string;
  email: string;
  avatar: string;
  role: string;
}

export const auth = {
  getToken(): string | null {
    if (typeof window === "undefined") return null;
    return sessionStorage.getItem(SESSION_MARKER);
  },

  setToken(_token = "cookie-session"): void {
    sessionStorage.setItem(SESSION_MARKER, "1");
  },

  async clearToken(): Promise<void> {
    if (typeof window !== "undefined") {
      sessionStorage.removeItem(SESSION_MARKER);
    }
    await fetch("/api/auth/logout", { method: "POST", keepalive: true }).catch(() => undefined);
  },

  getCurrentUser(): CurrentUser | null {
    if (!this.getToken()) return null;
    return { id: "1", name: "ARTEX", username: "ARTEX", email: "", avatar: "", role: "operator" };
  },
};
