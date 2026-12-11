import React, { useState } from "react";
import { ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import { normalizeTenantBranding, type AuthSession, type TenantBranding, type WorkspaceMembership } from "@khata/shared-types";

export interface AuthScreenProps {
  initialGatewayUrl: string;
  onAuthenticated: (session: AuthSession, branding: TenantBranding, gatewayUrl: string) => Promise<void>;
}

export function AuthScreen({ initialGatewayUrl, onAuthenticated }: AuthScreenProps) {
  const [mode, setMode] = useState<"login" | "onboard">("login");
  const [gatewayUrl, setGatewayUrl] = useState(initialGatewayUrl);
  const [tenantCode, setTenantCode] = useState("");
  const [identifier, setIdentifier] = useState("");
  const [phone, setPhone] = useState("");
  const [password, setPassword] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [gstin, setGstin] = useState("");
  const [workspaces, setWorkspaces] = useState<WorkspaceMembership[]>([]);
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);

  const client = new ErpApiClient({
    baseUrl: gatewayUrl.trim() || initialGatewayUrl,
    getToken: () => null
  });

  async function submitLogin(chosenCode?: string) {
    setBusy(true);
    setStatus("");
    try {
      const code = (chosenCode ?? tenantCode).trim();
      let branding: TenantBranding = {
        companyName: "Khata ERP",
        tenantCode: code || "default",
        primaryHex: "#0F766E",
        secondaryHex: "#1E293B",
        accentHex: "#F59E0B"
      };
      if (code) {
        try {
          const t = await client.resolveTenant({ code });
          branding = normalizeTenantBranding(t);
        } catch {
          // optional resolve
        }
      }
      const sess = await client.login({
        identifier: identifier.trim(),
        password,
        tenant_code: code || undefined,
        mfa_code: mfaCode.trim() || undefined,
        device_id: "mobile-expo"
      });
      if (sess.needs_workspace_selection && sess.workspaces && sess.workspaces.length > 0) {
        setWorkspaces(sess.workspaces);
        setStatus("Select a workspace below to sign in.");
        return;
      }
      setWorkspaces([]);
      await onAuthenticated(sess, branding, gatewayUrl.trim() || initialGatewayUrl);
    } catch (err) {
      setStatus(err instanceof Error ? err.message : "Login failed");
    } finally {
      setBusy(false);
    }
  }

  async function submitOnboard() {
    setBusy(true);
    setStatus("");
    try {
      const sess = await client.onboardBusiness({
        email: identifier.trim(),
        phone: phone.trim(),
        password,
        company_name: companyName.trim(),
        state_code: stateCode.trim() || "27",
        gstin: gstin.trim() || undefined,
        gst_regime: "REGULAR"
      });
      await onAuthenticated(
        sess,
        {
          companyName: companyName.trim(),
          tenantCode: sess.tenant_code || "default",
          primaryHex: "#0F766E",
          secondaryHex: "#1E293B",
          accentHex: "#F59E0B"
        },
        gatewayUrl.trim() || initialGatewayUrl
      );
    } catch (err) {
      setStatus(err instanceof Error ? err.message : "Onboarding failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: "#F8FAFC", padding: 20 }}>
      <View style={{ backgroundColor: "#1E293B", padding: 18, borderRadius: 12, marginBottom: 16 }}>
        <Text style={{ color: "#FFF", fontSize: 22, fontWeight: "700" }}>Khata ERP Mobile</Text>
        <Text style={{ color: "#CBD5E1", fontSize: 12, marginTop: 4 }}>Offline-First POS &amp; Khatabook Sync</Text>
      </View>

      <View style={{ flexDirection: "row", gap: 8, marginBottom: 14 }}>
        <TouchableOpacity
          onPress={() => setMode("login")}
          style={{
            flex: 1,
            padding: 10,
            borderRadius: 8,
            alignItems: "center",
            backgroundColor: mode === "login" ? "#0F766E" : "#E2E8F0"
          }}
        >
          <Text style={{ color: mode === "login" ? "#FFF" : "#1E293B", fontWeight: "700" }}>Sign In</Text>
        </TouchableOpacity>
        <TouchableOpacity
          onPress={() => setMode("onboard")}
          style={{
            flex: 1,
            padding: 10,
            borderRadius: 8,
            alignItems: "center",
            backgroundColor: mode === "onboard" ? "#0F766E" : "#E2E8F0"
          }}
        >
          <Text style={{ color: mode === "onboard" ? "#FFF" : "#1E293B", fontWeight: "700" }}>Onboard Business</Text>
        </TouchableOpacity>
      </View>

      <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10, gap: 10 }}>
        <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>Gateway API URL</Text>
        <TextInput
          value={gatewayUrl}
          onChangeText={setGatewayUrl}
          autoCapitalize="none"
          placeholder="http://localhost:8080"
          style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
        />

        {mode === "login" ? (
          <>
            <TextInput
              value={tenantCode}
              onChangeText={setTenantCode}
              autoCapitalize="none"
              placeholder="Workspace Tenant Code (optional if single workspace)"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={identifier}
              onChangeText={setIdentifier}
              autoCapitalize="none"
              placeholder="Email or Phone *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={password}
              onChangeText={setPassword}
              secureTextEntry
              placeholder="Password *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={mfaCode}
              onChangeText={setMfaCode}
              keyboardType="numeric"
              placeholder="TOTP MFA Code (if enabled)"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
          </>
        ) : (
          <>
            <TextInput
              value={companyName}
              onChangeText={setCompanyName}
              placeholder="Business / Store Name *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={identifier}
              onChangeText={setIdentifier}
              autoCapitalize="none"
              placeholder="Owner Email *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={phone}
              onChangeText={setPhone}
              keyboardType="phone-pad"
              placeholder="Owner Phone *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={password}
              onChangeText={setPassword}
              secureTextEntry
              placeholder="Password (6+ chars) *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={stateCode}
                onChangeText={setStateCode}
                placeholder="State (27)"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
              />
              <TextInput
                value={gstin}
                onChangeText={setGstin}
                placeholder="GSTIN (optional)"
                style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
              />
            </View>
          </>
        )}

        {status ? <Text style={{ color: "#DC2626", fontSize: 12 }}>{status}</Text> : null}

        {workspaces.map((ws) => (
          <TouchableOpacity
            key={ws.tenant_id}
            onPress={() => {
              setTenantCode(ws.tenant_code);
              void submitLogin(ws.tenant_code);
            }}
            style={{ backgroundColor: "#F0FDFA", borderWidth: 1, borderColor: "#0F766E", padding: 10, borderRadius: 8 }}
          >
            <Text style={{ fontWeight: "700", color: "#0F766E" }}>{ws.company_name}</Text>
            <Text style={{ fontSize: 11, color: "#475569" }}>
              {ws.tenant_code} • {ws.role_name}
            </Text>
          </TouchableOpacity>
        ))}

        <TouchableOpacity
          disabled={busy}
          onPress={() => void (mode === "login" ? submitLogin() : submitOnboard())}
          style={{ backgroundColor: "#0F766E", padding: 12, borderRadius: 8, alignItems: "center", opacity: busy ? 0.6 : 1 }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>
            {busy ? "Please wait..." : mode === "login" ? "Sign In" : "Create Business & Sign In"}
          </Text>
        </TouchableOpacity>
      </View>
    </ScrollView>
  );
}
