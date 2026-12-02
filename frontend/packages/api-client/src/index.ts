export interface ApiClientConfig {
  baseUrl: string;
  getToken: () => string | null;
}

export function createTraceparent(): string {
  const hex = (len: number) =>
    Array.from({ length: len }, () => Math.floor(Math.random() * 16).toString(16)).join("");
  return `00-${hex(32)}-${hex(16)}-01`;
}

export class ErpApiClient {
  constructor(private readonly cfg: ApiClientConfig) {}

  async mutate<TReq, TRes>(
    path: string,
    body: TReq,
    idempotencyKey: string,
    method: "POST" | "PUT" | "PATCH" = "POST"
  ): Promise<TRes> {
    const token = this.cfg.getToken();
    const res = await fetch(`${this.cfg.baseUrl}${path}`, {
      method,
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        "Idempotency-Key": idempotencyKey,
        traceparent: createTraceparent()
      },
      body: JSON.stringify(body)
    });
    if (!res.ok) {
      const errText = await res.text();
      throw new Error(`API ${res.status}: ${errText}`);
    }
    return (await res.json()) as TRes;
  }
}
