export type UiLocale = "en" | "hi";

export interface LocaleDictionary {
  menuLabels: Record<string, string>;
  khatabookTitle: string;
  youGotLabel: string;
  youGaveLabel: string;
  helpTitle: string;
  shortcutsTitle: string;
  glossaryTitle: string;
  glossary: { term: string; explanation: string }[];
}

const DICTS: Record<UiLocale, LocaleDictionary> = {
  en: {
    menuLabels: {},
    khatabookTitle: "Khatabook Ledgers",
    youGotLabel: "PAYMENT_IN (Credit / Received)",
    youGaveLabel: "POS_SALE (Debit / Udhaar Given)",
    helpTitle: "Quick Help & Shortcuts",
    shortcutsTitle: "Keyboard Shortcuts",
    glossaryTitle: "Shopkeeper Plain-Language Guide",
    glossary: [
      {
        term: "WAC (Weighted Average Cost)",
        explanation: "Automatically averages old stock cost with new purchase prices so daily profit stays exact."
      },
      {
        term: "Cash Collected vs. Accrual Profit",
        explanation: "Accrual profit includes credit sales; Cash Collected counts actual cash + UPI received today."
      },
      {
        term: "Monthly GST (GSTR-3B Net Payable)",
        explanation: "Output GST from sales minus Eligible Input Tax Credit (ITC) from purchase bills."
      },
      {
        term: "Non-Blocking Offline Sync",
        explanation: "Offline bills sync automatically; any stock conflict moves to Reconciliation without blocking new sales."
      }
    ]
  },
  hi: {
    menuLabels: {
      dashboard: "डैशबोर्ड (Dashboard)",
      pos: "त्वरित बिल (POS)",
      orders: "ऑनलाइन ऑर्डर (Orders)",
      sales: "बिक्री व वापसी (Sales)",
      khatabook: "खाता बही (Khatabook)",
      inventory: "स्टॉक व खरीद (Inventory)",
      eod: "दिन बंद व GST (Reports)",
      audit: "ऑडिट व जांच (Audit)",
      admin: "कंपनी व स्टाफ (Admin)",
      settings: "सेटिंग्स (Settings)",
      platform: "प्लेटफॉर्म (Platform)"
    },
    khatabookTitle: "खाता बही (Khatabook Ledgers)",
    youGotLabel: "जमा / पेमेंट मिला (Payment In)",
    youGaveLabel: "उधार दिया (Credit Given)",
    helpTitle: "त्वरित सहायता व शॉर्टकट (Quick Help)",
    shortcutsTitle: "कीबोर्ड शॉर्टकट",
    glossaryTitle: "सरल व्यापार गाइड",
    glossary: [
      {
        term: "WAC (औसत खरीद लागत)",
        explanation: "नए और पुराने माल की खरीद कीमत को मिलाकर सही औसत लागत निकालता है जिससे मुनाफा सटीक रहे।"
      },
      {
        term: "नकद बनाम कुल मुनाफा (Cash vs Profit)",
        explanation: "कुल मुनाफे में उधार बिक्री शामिल है; नकद कलेक्शन आज मिले असली कैश + UPI को दिखाता है।"
      },
      {
        term: "मासिक GST (GSTR-3B देय कर)",
        explanation: "बिक्री का GST (Output Tax) घटा खरीद बिलों का ITC = सरकार को जमा करने वाला शुद्ध GST।"
      },
      {
        term: "ऑफलाइन बिल सिंक (Offline Sync)",
        explanation: "इंटरनेट न होने पर भी बिल बनते हैं; सिंक के समय कोई स्टॉक अंतर हो तो वह अलग कतार में दिखता है।"
      }
    ]
  }
};

export function getUiDictionary(locale: UiLocale): LocaleDictionary {
  return DICTS[locale] || DICTS.en;
}
