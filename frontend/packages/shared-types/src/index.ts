export interface TenantBranding {
  companyName: string;
  tenantCode: string;
  logoLightUrl?: string;
  logoDarkUrl?: string;
  primaryHex: string;
  secondaryHex: string;
  accentHex: string;
  invoiceHeader?: string;
  invoiceFooter?: string;
}

export interface MenuItem {
  id: string;
  label: string;
  route: string;
  requiredPermission?: string;
  platformOnly?: boolean;
}

export const WORLD_STANDARD_MENU: MenuItem[] = [
  { id: "dashboard", label: "Dashboard", route: "/" },
  { id: "pos", label: "Quick Sale (POS)", route: "/sales/pos", requiredPermission: "sales:invoice:create" },
  { id: "sales", label: "Sales & Returns", route: "/sales", requiredPermission: "sales:invoice:read" },
  { id: "khatabook", label: "Khatabook Ledgers", route: "/khatabook", requiredPermission: "khatabook:customer:read" },
  { id: "inventory", label: "Inventory", route: "/inventory", requiredPermission: "inventory:item:read" },
  { id: "eod", label: "Daily Close & Reports", route: "/reports", requiredPermission: "reports:sales:read" },
  { id: "audit", label: "Audit & Traceability", route: "/audit", requiredPermission: "audit:log:read" },
  { id: "admin", label: "Company & Users", route: "/admin", requiredPermission: "tenant:admin:manage" },
  { id: "platform", label: "Platform Console", route: "/platform", platformOnly: true }
];

export function hasPermission(userPerms: string[], required?: string): boolean {
  if (!required) return true;
  if (userPerms.includes("*")) return true;
  return userPerms.includes(required);
}

/** Formats integer paise deterministically into INR display string without float drift. */
export function formatPaiseINR(paise: number): string {
  const negative = paise < 0;
  const abs = Math.abs(Math.trunc(paise));
  const rupees = Math.floor(abs / 100);
  const rem = String(abs % 100).padStart(2, "0");
  return `${negative ? "-" : ""}₹${rupees.toLocaleString("en-IN")}.${rem}`;
}
