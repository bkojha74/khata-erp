import type { TenantBranding } from "@khata/shared-types";

export interface ThemeTokens {
  primary: string;
  secondary: string;
  accent: string;
  surface: string;
  card: string;
  border: string;
  textPrimary: string;
  textMuted: string;
  danger: string;
  success: string;
}

const HEX_RE = /^#[0-9A-Fa-f]{6}$/;

export function safeHex(input: string | undefined, fallback: string): string {
  return input && HEX_RE.test(input.trim()) ? input.trim() : fallback;
}

export function buildThemeTokens(branding?: Partial<TenantBranding>): ThemeTokens {
  return {
    primary: safeHex(branding?.primaryHex, "#0F766E"),
    secondary: safeHex(branding?.secondaryHex, "#1E293B"),
    accent: safeHex(branding?.accentHex, "#F59E0B"),
    surface: "#F8FAFC",
    card: "#FFFFFF",
    border: "#E2E8F0",
    textPrimary: "#0F172A",
    textMuted: "#64748B",
    danger: "#DC2626",
    success: "#16A34A"
  };
}

export function toWebCssVariables(tokens: ThemeTokens): Record<string, string> {
  return {
    "--brand-primary": tokens.primary,
    "--brand-secondary": tokens.secondary,
    "--brand-accent": tokens.accent,
    "--brand-surface": tokens.surface,
    "--brand-card": tokens.card,
    "--brand-border": tokens.border,
    "--brand-text": tokens.textPrimary,
    "--brand-muted": tokens.textMuted,
    "--brand-danger": tokens.danger,
    "--brand-success": tokens.success
  };
}
