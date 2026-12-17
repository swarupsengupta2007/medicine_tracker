import { useEffect, useRef, useState } from 'react';
import { BrowserMultiFormatReader, type IScannerControls } from '@zxing/browser';
import { BarcodeFormat, DecodeHintType } from '@zxing/library';
import { Camera, Check, QrCode, RefreshCw, Sparkles, X } from 'lucide-react';

interface ScannerModalProps {
  open: boolean;
  initialMode?: 'barcode' | 'photo';
  onClose: () => void;
  onDetected: (rawCode: string) => void;
  onCapturePhotos?: (files: File[]) => void;
}

interface DetectedBarcode {
  rawValue: string;
}

declare global {
  interface Window {
    BarcodeDetector?: new (options?: { formats?: string[] }) => {
      detect: (source: ImageBitmapSource) => Promise<DetectedBarcode[]>;
    };
  }
}

export function ScannerModal({
  open,
  initialMode = 'barcode',
  onClose,
  onDetected,
  onCapturePhotos,
}: ScannerModalProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [mode, setMode] = useState<'barcode' | 'photo'>(initialMode);
  const [manualCode, setManualCode] = useState('');
  const [cameraError, setCameraError] = useState('');
  const [engineLabel, setEngineLabel] = useState('');
  const [snaps, setSnaps] = useState<Array<{ file: File; previewUrl: string }>>([]);
  const snapsRef = useRef(snaps);
  snapsRef.current = snaps;

  useEffect(() => {
    if (open) {
      setMode(initialMode);
      setSnaps((prev) => {
        prev.forEach((s) => URL.revokeObjectURL(s.previewUrl));
        return [];
      });
    }
  }, [open, initialMode]);

  useEffect(() => {
    return () => {
      snapsRef.current.forEach((s) => URL.revokeObjectURL(s.previewUrl));
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    let stream: MediaStream | null = null;
    let timerId: number | undefined;
    let zxingControls: IScannerControls | null = null;
    let canceled = false;

    async function startCamera() {
      setCameraError('');
      setEngineLabel('');
      if (!navigator.mediaDevices?.getUserMedia) {
        setCameraError('Live camera requires HTTPS or localhost. You can still upload a photo below.');
        return;
      }

      try {
        if (mode === 'photo') {
          setEngineLabel('Photo Snapshot Camera');
          stream = await navigator.mediaDevices.getUserMedia({
            video: {
              facingMode: { ideal: 'environment' },
              width: { ideal: 1920 },
              height: { ideal: 1080 },
            },
          });
          if (canceled || !videoRef.current) return;
          videoRef.current.srcObject = stream;
          await videoRef.current.play();
          return;
        }

        if (window.BarcodeDetector) {
          setEngineLabel('Native BarcodeDetector');
          stream = await navigator.mediaDevices.getUserMedia({
            video: { facingMode: 'environment' },
          });
          if (canceled || !videoRef.current) return;
          videoRef.current.srcObject = stream;
          await videoRef.current.play();

          const detector = new window.BarcodeDetector({
            formats: ['qr_code', 'data_matrix', 'ean_13', 'ean_8', 'upc_a', 'code_128'],
          });
          timerId = window.setInterval(async () => {
            if (!videoRef.current || videoRef.current.readyState < 2) return;
            try {
              const hits = await detector.detect(videoRef.current);
              if (hits.length > 0 && hits[0].rawValue) {
                onDetected(hits[0].rawValue);
                onClose();
              }
            } catch {
              // ignore transient frame read errors
            }
          }, 350);
          return;
        }

        // Cross-browser fallback (Safari/iOS, Firefox) via @zxing/browser
        if (!videoRef.current) return;
        setEngineLabel('ZXing Multi-Format Scanner');
        const hints = new Map();
        hints.set(DecodeHintType.POSSIBLE_FORMATS, [
          BarcodeFormat.QR_CODE,
          BarcodeFormat.DATA_MATRIX,
          BarcodeFormat.EAN_13,
          BarcodeFormat.EAN_8,
          BarcodeFormat.UPC_A,
          BarcodeFormat.CODE_128,
        ]);
        const reader = new BrowserMultiFormatReader(hints);
        zxingControls = await reader.decodeFromConstraints(
          { video: { facingMode: 'environment' } },
          videoRef.current,
          (result) => {
            if (canceled || !result) return;
            const text = result.getText();
            if (text) {
              onDetected(text);
              onClose();
            }
          },
        );
      } catch {
        setCameraError('Unable to access camera. Check browser permissions and HTTPS.');
      }
    }

    void startCamera();
    return () => {
      canceled = true;
      if (timerId) window.clearInterval(timerId);
      zxingControls?.stop();
      stream?.getTracks().forEach((t) => t.stop());
    };
  }, [open, mode, onClose, onDetected]);

  async function takeSnap() {
    const video = videoRef.current;
    if (!video || video.readyState < 2) return;
    const canvas = document.createElement('canvas');
    canvas.width = video.videoWidth || 1280;
    canvas.height = video.videoHeight || 720;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.drawImage(video, 0, 0, canvas.width, canvas.height);

    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.92));
    if (!blob) return;
    const file = new File([blob], `pack_snap_${snaps.length + 1}.jpg`, { type: 'image/jpeg' });
    const previewUrl = URL.createObjectURL(blob);
    setSnaps((prev) => [...prev, { file, previewUrl }]);
  }

  function submitPhotos() {
    if (snaps.length === 0 || !onCapturePhotos) return;
    onCapturePhotos(snaps.map((s) => s.file));
    onClose();
  }

  if (!open) return null;

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/60 flex items-center justify-center p-4">
      <div className="bg-white rounded-2xl max-w-lg w-full p-5 shadow-xl space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 bg-slate-100 p-1 rounded-xl">
            <button
              type="button"
              onClick={() => setMode('barcode')}
              className={`px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 ${
                mode === 'barcode' ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-600'
              }`}
            >
              <QrCode className="h-3.5 w-3.5 text-teal-600" />
              Barcode / QR
            </button>
            {onCapturePhotos && (
              <button
                type="button"
                onClick={() => setMode('photo')}
                className={`px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 ${
                  mode === 'photo' ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-600'
                }`}
              >
                <Camera className="h-3.5 w-3.5 text-indigo-600" />
                Snap Photo (OCR)
              </button>
            )}
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg hover:bg-slate-100">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="relative aspect-video bg-slate-950 rounded-xl overflow-hidden flex items-center justify-center">
          <video ref={videoRef} className="w-full h-full object-cover" muted playsInline />
          {engineLabel && (
            <span className="absolute top-2 left-2 bg-slate-900/75 text-white text-[10px] px-2 py-0.5 rounded-full">
              {engineLabel}
            </span>
          )}
        </div>

        {cameraError && (
          <p className="text-xs text-amber-700 bg-amber-50 border border-amber-200 rounded-lg p-2.5">
            {cameraError}
          </p>
        )}

        {mode === 'photo' ? (
          <div className="space-y-3">
            {snaps.length > 0 && (
              <div className="flex items-center gap-2 overflow-x-auto pb-1">
                {snaps.map((s, idx) => (
                  <div key={idx} className="relative w-16 h-16 shrink-0 rounded-lg overflow-hidden border border-slate-200">
                    <img src={s.previewUrl} alt={`Snap ${idx + 1}`} className="w-full h-full object-cover" />
                    <button
                      type="button"
                      onClick={() =>
                        setSnaps((prev) => {
                          const removed = prev[idx];
                          if (removed) URL.revokeObjectURL(removed.previewUrl);
                          return prev.filter((_, i) => i !== idx);
                        })
                      }
                      className="absolute top-0.5 right-0.5 bg-slate-900/80 text-white rounded-full p-0.5"
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </div>
                ))}
              </div>
            )}

            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                onClick={() => void takeSnap()}
                disabled={!!cameraError}
                className="flex-1 px-4 py-2 rounded-xl bg-slate-900 text-white text-xs font-semibold hover:bg-slate-800 disabled:opacity-50 flex items-center justify-center gap-1.5"
              >
                <Camera className="h-4 w-4" />
                {snaps.length === 0 ? 'Capture Photo' : 'Snap Another (Back Side)'}
              </button>

              <label className="px-3 py-2 rounded-xl border border-slate-300 text-xs font-medium hover:bg-slate-50 cursor-pointer flex items-center gap-1.5">
                <RefreshCw className="h-3.5 w-3.5" />
                Device Camera
                <input
                  type="file"
                  accept="image/*,.heic,.heif,.tif,.tiff"
                  capture="environment"
                  className="hidden"
                  onChange={(e) => {
                    const files = Array.from(e.target.files ?? []);
                    if (files.length > 0 && onCapturePhotos) {
                      onCapturePhotos(files);
                      onClose();
                    }
                  }}
                />
              </label>

              {snaps.length > 0 && (
                <button
                  type="button"
                  onClick={submitPhotos}
                  className="px-4 py-2 rounded-xl bg-indigo-600 text-white text-xs font-semibold hover:bg-indigo-700 flex items-center gap-1.5"
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  <Check className="h-3.5 w-3.5" /> Extract ({snaps.length})
                </button>
              )}
            </div>
          </div>
        ) : (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              if (manualCode.trim()) {
                onDetected(manualCode.trim());
                setManualCode('');
                onClose();
              }
            }}
            className="flex gap-2"
          >
            <input
              type="text"
              value={manualCode}
              onChange={(e) => setManualCode(e.target.value)}
              placeholder="Paste EAN or GS1 string e.g. (01)...(17)270800"
              className="flex-1 rounded-xl border border-slate-300 px-3 py-2 text-sm"
            />
            <button
              type="submit"
              className="px-3.5 py-2 rounded-xl bg-teal-600 text-white text-sm font-medium hover:bg-teal-700"
            >
              Apply
            </button>
          </form>
        )}
      </div>
    </div>
  );
}
