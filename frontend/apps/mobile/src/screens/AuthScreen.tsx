import React, { useState } from "react";
import { ActivityIndicator, KeyboardAvoidingView, Platform, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import { normalizeAuthSession, normalizeTenantBranding, type AuthSession, type TenantBranding, type WorkspaceMembership } from "@khata/shared-types";
import { MobileImagePickerField } from "../components/MobileImagePickerField";

export interface AuthScreenProps {
  initialGatewayUrl: string;
  onAuthenticated: (session: AuthSession, branding: TenantBranding, gatewayUrl: string) => Promise<void>;
}

export function AuthScreen({ initialGatewayUrl, onAuthenticated }: AuthScreenProps) {
  const [mode, setMode] = useState<"login" | "onboard">("login");
  const [showServerUrl, setShowServerUrl] = useState(false);
  const [gatewayUrl, setGatewayUrl] = useState(initialGatewayUrl);
  const [tenantCode, setTenantCode] = useState("");
  const [identifier, setIdentifier] = useState("");
  const [phone, setPhone] = useState("");
  const [password, setPassword] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [postalCode, setPostalCode] = useState("");
  const [gstin, setGstin] = useState("");
  const [shopImageUrl, setShopImageUrl] = useState("");
  const [customerName, setCustomerName] = useState("");
  const [customerPostal, setCustomerPostal] = useState("");
  const [mfaPrompted, setMfaPrompted] = useState(false);
  const [setupToken, setSetupToken] = useState("");
  const [workspaces, setWorkspaces] = useState<WorkspaceMembership[]>([]);
  const [status, setStatus] = useState("");
  const [statusTone, setStatusTone] = useState<"error" | "info">("error");
  const [busy, setBusy] = useState(false);

  const resolvedGwUrl = gatewayUrl.trim() || initialGatewayUrl;
  const gwUrlBlocked =
    typeof __DEV__ !== "undefined" &&
    !__DEV__ &&
    !/^https:\/\//i.test(resolvedGwUrl);

  const client = new ErpApiClient({
    baseUrl: gwUrlBlocked ? "https://invalid-cleartext-gateway.local" : resolvedGwUrl,
    getToken: () => null
  });

  async function submitLogin(chosenCode?: string) {
    if (gwUrlBlocked) {
      setStatusTone("error");
      setStatus("Production builds require an HTTPS Gateway API URL.");
      return;
    }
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
        setStatusTone("info");
        setStatus("Select a workspace below to sign in.");
        return;
      }
      if (sess.needs_workspace_setup) {
        setSetupToken(sess.setup_token || "");
        setStatusTone("info");
        setStatus(
          sess.setup_reason === "PENDING_APPROVAL"
            ? "Account pending approval by your Workspace Admin, or tap Browse Nearby Shops below to shop online."
            : "Account verified! Tap Browse Nearby Shops below to order from local stores."
        );
        return;
      }
      setSetupToken("");
      setWorkspaces([]);
      await onAuthenticated(sess, branding, gatewayUrl.trim() || initialGatewayUrl);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Login failed";
      if (msg.toLowerCase().includes("mfa")) {
        setMfaPrompted(true);
      }
      setStatusTone("error");
      setStatus(msg);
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
        postal_code: postalCode.trim() || undefined,
        gstin: gstin.trim() || undefined,
        gst_regime: "REGULAR",
        shop_image_url: shopImageUrl.trim() || undefined,
        device_id: "mobile-expo"
      });
      await onAuthenticated(
        sess,
        {
          companyName: companyName.trim(),
          tenantCode: sess.tenant_code || "default",
          shopImageUrl: shopImageUrl.trim() || undefined,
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
    <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === "ios" ? "padding" : undefined}>
      <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, backgroundColor: "#F8FAFC", padding: 20 }}>
      <View style={{ backgroundColor: "#1E293B", padding: 18, borderRadius: 12, marginBottom: 16 }}>
        <Text style={{ color: "#FFF", fontSize: 22, fontWeight: "700" }}>Khata ERP Mobile</Text>
        <Text style={{ color: "#CBD5E1", fontSize: 12, marginTop: 4 }}>Offline-First POS &amp; Khatabook Sync</Text>
      </View>

      <View style={{ flexDirection: "row", gap: 8, marginBottom: 14 }}>
        <TouchableOpacity
          onPress={() => {
            setMode("login");
            setStatus("");
            setMfaPrompted(false);
            setWorkspaces([]);
          }}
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
          onPress={() => {
            setMode("onboard");
            setStatus("");
            setMfaPrompted(false);
            setWorkspaces([]);
          }}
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
        {mode === "login" ? (
          <>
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
            {mfaPrompted && (
              <TextInput
                value={mfaCode}
                onChangeText={setMfaCode}
                keyboardType="numeric"
                placeholder="TOTP MFA Code (6 digits)"
                style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
              />
            )}
            <TouchableOpacity onPress={() => setShowServerUrl((v) => !v)} style={{ alignSelf: "flex-end" }}>
              <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>
                {showServerUrl ? "Hide Server URL" : "Configure Server URL"}
              </Text>
            </TouchableOpacity>
            {showServerUrl && (
              <TextInput
                value={gatewayUrl}
                onChangeText={setGatewayUrl}
                autoCapitalize="none"
                placeholder="http://10.0.2.2:8080"
                style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
              />
            )}
          </>
        ) : (
          <>
            <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>Gateway API URL</Text>
            <TextInput
              value={gatewayUrl}
              onChangeText={setGatewayUrl}
              autoCapitalize="none"
              placeholder="http://10.0.2.2:8080"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={companyName}
              onChangeText={setCompanyName}
              placeholder="Business / Store Name *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={postalCode}
              onChangeText={setPostalCode}
              keyboardType="numeric"
              placeholder="Local ZIP / PIN Code (e.g. 400001)"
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
            <MobileImagePickerField
              label="Shop / Office Image (optional — uploaded to CDN)"
              value={shopImageUrl}
              onChange={setShopImageUrl}
              onUpload={(blob) => client.uploadOnboardMedia(blob, "shop")}
            />
            <TextInput
              value={tenantCode}
              onChangeText={setTenantCode}
              autoCapitalize="none"
              placeholder="Workspace Tenant Code (optional)"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
            <TextInput
              value={mfaCode}
              onChangeText={setMfaCode}
              keyboardType="numeric"
              placeholder="TOTP MFA Code (optional)"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 9 }}
            />
          </>
        )}

        {busy && (
          <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
            <ActivityIndicator size="small" color="#0F766E" />
            <Text style={{ fontSize: 12, color: "#0F766E", fontWeight: "600" }}>Please wait...</Text>
          </View>
        )}
        {status ? (
          <View
            style={{
              padding: 8,
              borderRadius: 6,
              backgroundColor: statusTone === "info" ? "#F0FDFA" : "#FEF2F2",
              borderWidth: 1,
              borderColor: statusTone === "info" ? "#99F6E4" : "#FECACA"
            }}
          >
            <Text style={{ color: statusTone === "info" ? "#0F766E" : "#DC2626", fontSize: 12, fontWeight: "600" }}>{status}</Text>
          </View>
        ) : null}

        {setupToken ? (
          <View style={{ gap: 8, padding: 10, borderRadius: 8, backgroundColor: "#EFF6FF", borderWidth: 1, borderColor: "#BFDBFE" }}>
            <Text style={{ fontSize: 12, fontWeight: "700", color: "#1E3A8A" }}>
              Set Locality PIN for Nearby Shops
            </Text>
            <TextInput
              value={customerName}
              onChangeText={setCustomerName}
              placeholder="Your Full Name (optional)"
              style={{ backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TextInput
              value={customerPostal}
              onChangeText={setCustomerPostal}
              keyboardType="numeric"
              placeholder="Your ZIP / PIN Code (e.g. 400001)"
              style={{ backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TouchableOpacity
              disabled={busy}
              onPress={async () => {
                setBusy(true);
                try {
                  const res = await client.setupWorkspace(setupToken, {
                    action: "customer",
                    name: customerName.trim() || undefined,
                    postal_code: customerPostal.trim() || undefined
                  });
                  const custSess = normalizeAuthSession(res);
                  setSetupToken("");
                  await onAuthenticated(
                    custSess,
                    {
                      companyName: "Nearby Shops",
                      tenantCode: "marketplace",
                      primaryHex: "#0F766E",
                      secondaryHex: "#1E293B",
                      accentHex: "#F59E0B"
                    },
                    gatewayUrl.trim() || initialGatewayUrl
                  );
                } catch (err) {
                  setStatus(err instanceof Error ? err.message : "Failed to open shops");
                } finally {
                  setBusy(false);
                }
              }}
              style={{ backgroundColor: "#1D4ED8", padding: 12, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>Browse Nearby Shops ›</Text>
            </TouchableOpacity>
          </View>
        ) : null}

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
    </KeyboardAvoidingView>
  );
}
