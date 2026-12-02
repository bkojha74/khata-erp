import type { TenantBranding } from "@khata/shared-types";

export interface ThemeTokens {
  primary: string;
  secondary: string;
  accent: string;
  surface: string;
  textPrimary: string;
}

export function buildThemeTokens(branding?: Partial<TenantBranding>): ThemeTokens {
  return {
    primary: branding?.primaryHex ?? "#0F766E",
    secondary: branding?.secondaryHex ?? "#1E293B",
    accent: branding?.accentHex ?? "#F59E0B",
    surface: "#F8FAFC",
    textPrimary: "#0F172A"
  };
}

export function toWebCssVariables(tokens: ThemeTokens): Record<string, string> {
  return {
    "--brand-primary": tokens.primary,
    "--brand-secondary": tokens.secondary,
    "--brand-accent": tokens.accent,
    "--brand-surface": tokens.surface,
    "--brand-text": tokens.textPrimary
  };
}
