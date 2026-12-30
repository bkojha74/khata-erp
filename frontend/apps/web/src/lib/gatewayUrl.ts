const LOCAL_FALLBACK_URL = "http://localhost:8080";

function isLocalhostUrl(url: string): boolean {
  return /^https?:\/\/(localhost|127\.0\.0\.1)(:\d+)?(\/|$)/i.test(url.trim());
}

function isLocalhostHost(hostname: string): boolean {
  return hostname === "localhost" || hostname === "127.0.0.1";
}

function normalizeConfiguredUrl(raw: string | undefined): string {
  const cleaned = (raw ?? "").trim().replace(/^['"]+|['"]+$/g, "").replace(/\/+$/, "");
  return /^https?:\/\/.+/i.test(cleaned) ? cleaned : "";
}

/**
 * Resolve the Gateway BFF base URL for browser and SSR execution.
 * Behind a same-origin Load Balancer (non-localhost host), fall back to
 * window.location.origin when NEXT_PUBLIC_GATEWAY_URL is unset or defaulted
 * to localhost at image build time.
 */
export function resolveGatewayUrl(): string {
  const configured = normalizeConfiguredUrl(process.env.NEXT_PUBLIC_GATEWAY_URL);

  if (typeof window !== "undefined") {
    if (configured && (!isLocalhostUrl(configured) || isLocalhostHost(window.location.hostname))) {
      return configured;
    }
    if (!isLocalhostHost(window.location.hostname)) {
      if (window.location.port === "3000") {
        return `${window.location.protocol}//${window.location.hostname}:8080`;
      }
      return window.location.origin.replace(/\/+$/, "");
    }
  }

  return configured || LOCAL_FALLBACK_URL;
}
