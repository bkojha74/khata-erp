import React, { useEffect, useState } from "react";
import { Modal, Text, TextInput, TouchableOpacity, View } from "react-native";

declare const require: ((id: string) => unknown) | undefined;

interface CameraModuleLike {
  Camera?: {
    requestCameraPermissionsAsync?: () => Promise<{ granted: boolean }>;
  };
  CameraView?: React.ComponentType<{
    style?: Record<string, unknown>;
    barcodeScannerSettings?: Record<string, unknown>;
    onBarcodeScanned?: (res: { data?: string }) => void;
  }>;
}

/**
 * Runtime camera barcode scanner with manual fallback when running in environments
 * without expo-camera native permissions (e.g. simulator or denied camera access).
 */
export function BarcodeScanModal({
  visible,
  onScanned,
  onClose
}: {
  visible: boolean;
  onScanned: (code: string) => void;
  onClose: () => void;
}) {
  const [manualCode, setManualCode] = useState("");
  const [hasPermission, setHasPermission] = useState<boolean | null>(null);
  const [camMod, setCamMod] = useState<CameraModuleLike | null>(null);

  useEffect(() => {
    if (!visible) return;
    setManualCode("");
    let loaded: CameraModuleLike | null = null;
    try {
      if (typeof require === "function") {
        loaded = require("expo-camera") as CameraModuleLike;
      }
    } catch {
      loaded = null;
    }
    setCamMod(loaded);
    if (loaded?.Camera?.requestCameraPermissionsAsync) {
      void loaded.Camera.requestCameraPermissionsAsync()
        .then((res) => setHasPermission(Boolean(res?.granted)))
        .catch(() => setHasPermission(false));
    } else {
      setHasPermission(false);
    }
  }, [visible]);

  const CameraViewComp = camMod?.CameraView;

  return (
    <Modal visible={visible} animationType="slide" transparent onRequestClose={onClose}>
      <View style={{ flex: 1, backgroundColor: "rgba(15, 23, 42, 0.72)", justifyContent: "center", padding: 16 }}>
        <View style={{ backgroundColor: "#FFF", borderRadius: 12, padding: 16, gap: 12 }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
            <Text style={{ fontSize: 16, fontWeight: "700", color: "#0F172A" }}>Scan Item Barcode / EAN</Text>
            <TouchableOpacity onPress={onClose} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 5, borderRadius: 6 }}>
              <Text style={{ fontWeight: "700", color: "#1E293B" }}>Close</Text>
            </TouchableOpacity>
          </View>

          {hasPermission && CameraViewComp ? (
            <View style={{ height: 240, borderRadius: 10, overflow: "hidden", backgroundColor: "#0F172A" }}>
              <CameraViewComp
                style={{ flex: 1 }}
                barcodeScannerSettings={{ barcodeTypes: ["ean13", "ean8", "upc_a", "upc_e", "code128", "code39", "qr"] }}
                onBarcodeScanned={(event) => {
                  const code = (event?.data || "").trim();
                  if (code) {
                    onScanned(code);
                    onClose();
                  }
                }}
              />
            </View>
          ) : (
            <View style={{ padding: 12, borderRadius: 8, backgroundColor: "#F8FAFC", borderWidth: 1, borderColor: "#E2E8F0" }}>
              <Text style={{ fontSize: 12, color: "#475569" }}>
                Point your USB/Bluetooth scanner or enter the EAN/SKU code below:
              </Text>
            </View>
          )}

          <View style={{ flexDirection: "row", gap: 8 }}>
            <TextInput
              value={manualCode}
              onChangeText={setManualCode}
              autoFocus={!hasPermission}
              placeholder="Enter barcode / SKU..."
              onSubmitEditing={() => {
                if (manualCode.trim()) {
                  onScanned(manualCode.trim());
                  onClose();
                }
              }}
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 9 }}
            />
            <TouchableOpacity
              onPress={() => {
                if (manualCode.trim()) {
                  onScanned(manualCode.trim());
                  onClose();
                }
              }}
              style={{ backgroundColor: "#0F766E", paddingHorizontal: 14, borderRadius: 8, justifyContent: "center" }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>Apply</Text>
            </TouchableOpacity>
          </View>
        </View>
      </View>
    </Modal>
  );
}
