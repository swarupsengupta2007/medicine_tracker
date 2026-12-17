import { useEffect, useRef, useState } from 'react';
import { BrowserMultiFormatReader, type IScannerControls } from '@zxing/browser';
import { BarcodeFormat, DecodeHintType } from '@zxing/library';
import { QrCode, X } from 'lucide-react';

interface ScannerModalProps {
  open: boolean;
  onClose: () => void;
  onDetected: (rawCode: string) => void;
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

export function ScannerModal({ open, onClose, onDetected }: ScannerModalProps) {
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [manualCode, setManualCode] = useState('');
  const [cameraError, setCameraError] = useState('');
  const [engineLabel, setEngineLabel] = useState('');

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
        setCameraError('Camera access requires HTTPS or localhost.');
        return;
      }

      try {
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
  }, [open, onClose, onDetected]);

  if (!open) return null;

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/60 flex items-center justify-center p-4">
      <div className="bg-white rounded-2xl max-w-md w-full p-5 shadow-xl space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <div className="flex items-center gap-2 font-semibold text-slate-900">
              <QrCode className="h-5 w-5 text-teal-600" />
              Scan Barcode or GS1 QR
            </div>
            {engineLabel && <p className="text-[11px] text-slate-500 mt-0.5">{engineLabel}</p>}
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg hover:bg-slate-100">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="aspect-video bg-slate-950 rounded-xl overflow-hidden flex items-center justify-center">
          <video ref={videoRef} className="w-full h-full object-cover" muted playsInline />
        </div>

        {cameraError && (
          <p className="text-xs text-amber-700 bg-amber-50 border border-amber-200 rounded-lg p-2.5">
            {cameraError}
          </p>
        )}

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
      </div>
    </div>
  );
}
