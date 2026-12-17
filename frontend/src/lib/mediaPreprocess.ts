const MAX_EDGE_PX = 1400;
const MAX_PDF_PAGES = 3;

export function detectKind(file: File): 'pdf' | 'heif' | 'tiff' | 'image' {
  const name = file.name.toLowerCase();
  const mime = file.type.toLowerCase();
  if (mime === 'application/pdf' || name.endsWith('.pdf')) return 'pdf';
  if (mime === 'image/heic' || mime === 'image/heif' || /\.(heic|heif)$/i.test(name)) return 'heif';
  if (mime === 'image/tiff' || /\.(tif|tiff)$/i.test(name)) return 'tiff';
  return 'image';
}

function drawScaledCanvas(
  source: CanvasImageSource,
  width: number,
  height: number,
  mime: 'image/jpeg' | 'image/png',
  quality?: number,
): Promise<Blob | null> {
  let targetW = width;
  let targetH = height;
  const longest = Math.max(width, height);
  if (longest > MAX_EDGE_PX) {
    const ratio = MAX_EDGE_PX / longest;
    targetW = Math.max(1, Math.round(width * ratio));
    targetH = Math.max(1, Math.round(height * ratio));
  }

  const canvas = document.createElement('canvas');
  canvas.width = targetW;
  canvas.height = targetH;
  const ctx = canvas.getContext('2d');
  if (!ctx) return Promise.resolve(null);
  ctx.fillStyle = '#ffffff';
  ctx.fillRect(0, 0, targetW, targetH);
  ctx.drawImage(source, 0, 0, targetW, targetH);

  return new Promise((resolve) => canvas.toBlob(resolve, mime, quality));
}

async function downscaleBrowserImage(blob: Blob, filename: string, preferPng = false): Promise<File> {
  try {
    const bitmap = await createImageBitmap(blob);
    try {
      if (Math.max(bitmap.width, bitmap.height) <= MAX_EDGE_PX && blob.size <= 1.8 * 1024 * 1024) {
        return new File([blob], filename, { type: blob.type || 'image/jpeg' });
      }
      const outMime = preferPng ? 'image/png' : 'image/jpeg';
      const scaled = await drawScaledCanvas(bitmap, bitmap.width, bitmap.height, outMime, preferPng ? undefined : 0.88);
      if (scaled) {
        const nextName = filename.replace(/\.[^.]+$/, '') + (preferPng ? '.png' : '.jpg');
        return new File([scaled], nextName, { type: outMime });
      }
    } finally {
      bitmap.close();
    }
  } catch {
    // Fallback cleanly to uploading original bytes to backend normalizer.
  }
  return new File([blob], filename, { type: blob.type || 'application/octet-stream' });
}

async function renderPdfPages(file: File): Promise<File[]> {
  try {
    const pdfjsLib = await import('pdfjs-dist');
    pdfjsLib.GlobalWorkerOptions.workerSrc = new URL(
      'pdfjs-dist/build/pdf.worker.min.mjs',
      import.meta.url,
    ).toString();

    const data = await file.arrayBuffer();
    const doc = await pdfjsLib.getDocument({ data }).promise;
    const total = Math.min(doc.numPages, MAX_PDF_PAGES);
    const out: File[] = [];

    for (let pageNo = 1; pageNo <= total; pageNo += 1) {
      const page = await doc.getPage(pageNo);
      const baseVp = page.getViewport({ scale: 1 });
      const longest = Math.max(baseVp.width, baseVp.height, 1);
      const scale = Math.min(2.2, Math.max(1.2, MAX_EDGE_PX / longest));
      const viewport = page.getViewport({ scale });

      const canvas = document.createElement('canvas');
      canvas.width = Math.round(viewport.width);
      canvas.height = Math.round(viewport.height);
      const ctx = canvas.getContext('2d');
      if (!ctx) continue;
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, canvas.width, canvas.height);

      await page.render({ canvas, canvasContext: ctx, viewport }).promise;
      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'));
      if (blob) {
        out.push(
          new File([blob], `${file.name.replace(/\.pdf$/i, '')}_page${pageNo}.png`, {
            type: 'image/png',
          }),
        );
      }
    }
    return out;
  } catch {
    return [];
  }
}

async function convertHeifToJpeg(file: File): Promise<File> {
  try {
    const { heicTo } = await import('heic-to');
    const converted = await heicTo({
      blob: file,
      type: 'image/jpeg',
      quality: 0.9,
    });
    const outBlob = Array.isArray(converted) ? converted[0] : converted;
    return await downscaleBrowserImage(outBlob, file.name.replace(/\.(heic|heif)$/i, '.jpg'));
  } catch {
    // Fall back to server-side pure-Go HEIC decoder / Gemini native HEIF support.
    return file;
  }
}

export async function prepareMediaUpload(files: File[]): Promise<FormData> {
  const fd = new FormData();
  for (const file of files) {
    const kind = detectKind(file);
    if (kind === 'pdf') {
      fd.append('files', file);
      const pages = await renderPdfPages(file);
      for (const pageImg of pages) {
        fd.append('rendered_pages', pageImg);
      }
      continue;
    }
    if (kind === 'heif') {
      const converted = await convertHeifToJpeg(file);
      fd.append('files', converted);
      continue;
    }
    if (kind === 'tiff') {
      // Backend decodes TIFF cleanly via pure-Go golang.org/x/image/tiff.
      fd.append('files', file);
      continue;
    }
    const normalized = await downscaleBrowserImage(file, file.name, file.type === 'image/png');
    fd.append('files', normalized);
  }
  return fd;
}
