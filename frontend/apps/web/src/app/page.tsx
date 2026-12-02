import React from "react";
import { ErpAppShell } from "../components/ErpAppShell";

export default function DashboardPage() {
  const sampleTenant = {
    companyName: "Sharma Traders",
    tenantCode: "sharma-traders-01j9a1",
    primaryHex: "#0F766E",
    secondaryHex: "#1E293B",
    accentHex: "#F59E0B"
  };

  return (
    <ErpAppShell branding={sampleTenant} userPermissions={["*"]}>
      <section style={{ display: "grid", gridTemplateColumns: "repeat(4, minmax(0, 1fr))", gap: 16 }}>
        <div>Daily Sales: ₹11,800.00</div>
        <div>Daily Profit: ₹2,500.00</div>
        <div>Khatabook Receivables: ₹48,200.00</div>
        <div>Low Stock SKUs: 4</div>
      </section>
    </ErpAppShell>
  );
}
