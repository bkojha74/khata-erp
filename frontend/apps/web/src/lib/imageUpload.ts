export async function compressImageForUpload(file: File, maxDimension = 1200, quality = 0.84): Promise<Blob> {
  if (typeof window === "undefined" || typeof document === "undefined") {
    return file;
  }
  if (!file.type.startsWith("image/") || file.type === "image/gif" || file.size <= 250 * 1024) {
    return file;
  }
  const objectUrl = URL.createObjectURL(file);
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error("Could not decode selected image"));
      el.src = objectUrl;
    });
    const ratio = Math.min(1, maxDimension / Math.max(img.width || 1, img.height || 1));
    const width = Math.max(1, Math.round((img.width || 1) * ratio));
    const height = Math.max(1, Math.round((img.height || 1) * ratio));
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext("2d");
    if (!ctx) return file;
    ctx.drawImage(img, 0, 0, width, height);
    const outType = file.type === "image/png" || file.type === "image/webp" ? "image/webp" : "image/jpeg";
    const compressed = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, outType, quality));
    if (compressed && compressed.size > 0 && compressed.size < file.size) {
      return compressed;
    }
    return file;
  } catch {
    return file;
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}
