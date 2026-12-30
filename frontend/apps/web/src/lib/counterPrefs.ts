import type { UiLocale } from "@khata/shared-types";

export interface CounterPrefs {
  defaultPaymentMode: "CASH" | "UPI" | "CREDIT";
  showOfferBadges: boolean;
  enforceCreditLimitDefault: boolean;
  compactReceipt: boolean;
  autoPrintReceipt: boolean;
  upiVpa: string;
  uiLocale: UiLocale;
  practiceModeBanner: boolean;
}

export const COUNTER_PREFS_KEY = "khata_counter_prefs_v1";

export const DEFAULT_COUNTER_PREFS: CounterPrefs = {
  defaultPaymentMode: "CASH",
  showOfferBadges: true,
  enforceCreditLimitDefault: true,
  compactReceipt: false,
  autoPrintReceipt: false,
  upiVpa: "",
  uiLocale: "en",
  practiceModeBanner: false
};

export function readCounterPrefs(): CounterPrefs {
  if (typeof window === "undefined") return DEFAULT_COUNTER_PREFS;
  try {
    const raw = window.localStorage.getItem(COUNTER_PREFS_KEY);
    if (!raw) return DEFAULT_COUNTER_PREFS;
    return { ...DEFAULT_COUNTER_PREFS, ...(JSON.parse(raw) as Partial<CounterPrefs>) };
  } catch {
    return DEFAULT_COUNTER_PREFS;
  }
}

export function writeCounterPrefs(next: CounterPrefs): void {
  if (typeof window === "undefined") return;
  window.localStorage.setItem(COUNTER_PREFS_KEY, JSON.stringify(next));
  window.dispatchEvent(new Event("khata:prefs-updated"));
}
