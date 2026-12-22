export interface DetectedLocation {
  postalCode?: string;
  city?: string;
  stateName?: string;
  stateCode?: string;
  source: "gps" | "ip" | "pincode";
}

const STATE_NAME_TO_GST_CODE: Record<string, string> = {
  "jammu and kashmir": "01",
  "jammu & kashmir": "01",
  "himachal pradesh": "02",
  "punjab": "03",
  "chandigarh": "04",
  "uttarakhand": "05",
  "haryana": "06",
  "delhi": "07",
  "national capital territory of delhi": "07",
  "nct of delhi": "07",
  "rajasthan": "08",
  "uttar pradesh": "09",
  "bihar": "10",
  "sikkim": "11",
  "arunachal pradesh": "12",
  "nagaland": "13",
  "manipur": "14",
  "mizoram": "15",
  "tripura": "16",
  "meghalaya": "17",
  "assam": "18",
  "west bengal": "19",
  "jharkhand": "20",
  "odisha": "21",
  "orissa": "21",
  "chhattisgarh": "22",
  "madhya pradesh": "23",
  "gujarat": "24",
  "dadra and nagar haveli and daman and diu": "26",
  "maharashtra": "27",
  "karnataka": "29",
  "goa": "30",
  "lakshadweep": "31",
  "kerala": "32",
  "tamil nadu": "33",
  "puducherry": "34",
  "pondicherry": "34",
  "andaman and nicobar islands": "35",
  "telangana": "36",
  "andhra pradesh": "37",
  "ladakh": "38"
};

export function lookupGstStateCode(stateName?: string): string | undefined {
  if (!stateName) return undefined;
  return STATE_NAME_TO_GST_CODE[stateName.trim().toLowerCase()];
}

export async function detectIpLocation(): Promise<DetectedLocation | null> {
  try {
    const res = await fetch("https://ipwho.is/", { cache: "no-store" });
    if (res.ok) {
      const data = (await res.json()) as {
        success?: boolean;
        postal?: string;
        city?: string;
        region?: string;
      };
      if (data.success !== false && (data.postal || data.region || data.city)) {
        return {
          postalCode: data.postal?.trim() || undefined,
          city: data.city?.trim() || undefined,
          stateName: data.region?.trim() || undefined,
          stateCode: lookupGstStateCode(data.region),
          source: "ip"
        };
      }
    }
  } catch {
    // try backup IP endpoint
  }

  try {
    const res = await fetch("https://ipapi.co/json/", { cache: "no-store" });
    if (res.ok) {
      const data = (await res.json()) as {
        postal?: string;
        city?: string;
        region?: string;
      };
      if (data.postal || data.region || data.city) {
        return {
          postalCode: data.postal?.trim() || undefined,
          city: data.city?.trim() || undefined,
          stateName: data.region?.trim() || undefined,
          stateCode: lookupGstStateCode(data.region),
          source: "ip"
        };
      }
    }
  } catch {
    // offline or blocked
  }
  return null;
}

export async function detectBrowserLocation(): Promise<DetectedLocation | null> {
  if (typeof navigator !== "undefined" && navigator.geolocation) {
    try {
      const coords = await new Promise<GeolocationCoordinates>((resolve, reject) => {
        navigator.geolocation.getCurrentPosition(
          (pos) => resolve(pos.coords),
          (err) => reject(err),
          { enableHighAccuracy: false, timeout: 6000, maximumAge: 300000 }
        );
      });
      const url = `https://nominatim.openstreetmap.org/reverse?format=jsonv2&lat=${encodeURIComponent(
        String(coords.latitude)
      )}&lon=${encodeURIComponent(String(coords.longitude))}&addressdetails=1`;
      const res = await fetch(url, { headers: { Accept: "application/json" } });
      if (res.ok) {
        const data = (await res.json()) as {
          address?: {
            postcode?: string;
            city?: string;
            town?: string;
            village?: string;
            state_district?: string;
            state?: string;
          };
        };
        const addr = data.address;
        if (addr && (addr.postcode || addr.state || addr.city || addr.town)) {
          return {
            postalCode: addr.postcode?.trim() || undefined,
            city: (addr.city || addr.town || addr.village || addr.state_district)?.trim() || undefined,
            stateName: addr.state?.trim() || undefined,
            stateCode: lookupGstStateCode(addr.state),
            source: "gps"
          };
        }
      }
    } catch {
      // fall through to IP geolocation
    }
  }
  return detectIpLocation();
}

export async function lookupIndianPincode(pin: string): Promise<DetectedLocation | null> {
  const clean = pin.trim();
  if (!/^\d{6}$/.test(clean)) return null;
  try {
    const res = await fetch(`https://api.postalpincode.in/pincode/${clean}`, { cache: "no-store" });
    if (!res.ok) return null;
    const data = (await res.json()) as Array<{
      Status?: string;
      PostOffice?: Array<{ District?: string; State?: string }>;
    }>;
    const po = data?.[0]?.Status === "Success" ? data[0].PostOffice?.[0] : undefined;
    if (!po) return null;
    return {
      postalCode: clean,
      city: po.District?.trim() || undefined,
      stateName: po.State?.trim() || undefined,
      stateCode: lookupGstStateCode(po.State),
      source: "pincode"
    };
  } catch {
    return null;
  }
}
