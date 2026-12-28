export function formatFriendlyError(err: unknown, fallback = "Request could not be completed. Please try again."): string {
  const raw = err instanceof Error ? err.message : typeof err === "string" ? err : "";
  if (!raw.trim()) return fallback;

  // Unwrap ApiError formatting: "API 400: {\"code\":\"...\",\"message\":\"...\"}"
  const apiMatch = /^API\s+(\d{3}):\s*([\s\S]+)$/.exec(raw.trim());
  if (apiMatch) {
    const status = Number(apiMatch[1]);
    const body = apiMatch[2].trim();
    try {
      const parsed = JSON.parse(body) as { code?: string; message?: string };
      if (parsed.message && parsed.message.trim()) {
        return parsed.message.trim();
      }
      if (parsed.code === "FORBIDDEN") return "You do not have permission to perform this action.";
      if (parsed.code === "UNAUTHORIZED") return "Your session expired. Please sign in again.";
      if (parsed.code === "ACCOUNT_LOCKED") return "Too many failed attempts. Please wait 15 minutes and try again.";
    } catch {
      // fall through to status/body fallback
    }
    if (status === 401) return "Your session expired. Please sign in again.";
    if (status === 403) return "You do not have permission to perform this action.";
    if (status === 429) return "Too many requests in a short time. Please wait a moment and retry.";
    if (status >= 500) return "Server is temporarily busy. Please try again in a few seconds.";
    return body || fallback;
  }

  return raw;
}
