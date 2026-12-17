package api

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/swarup/medicine_tracker/backend/internal/ai"
	"github.com/swarup/medicine_tracker/backend/internal/media"
)

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	payload, err := s.lookup.AI().Settings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load AI settings")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleUpdateAISettings(w http.ResponseWriter, r *http.Request) {
	var upd ai.SettingsUpdate
	if err := decodeJSON(r, &upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid AI settings payload")
		return
	}
	payload, err := s.lookup.AI().UpdateSettings(r.Context(), upd)
	if err != nil {
		var valErr ai.ValidationError
		if errors.As(err, &valErr) {
			writeError(w, http.StatusBadRequest, valErr.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save AI settings")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleTestAIProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Section  ai.Section `json:"section"`
		Provider string     `json:"provider"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid test request payload")
		return
	}
	outcome := s.lookup.AI().TestBackend(r.Context(), req.Section, req.Provider)
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) handleProbeAIModels(w http.ResponseWriter, r *http.Request) {
	var req ai.ProbeModelsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid model probe request payload")
		return
	}
	outcome := s.lookup.AI().ProbeModels(r.Context(), req)
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) handleLookupImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxTotalUploadBytes+(2<<20))
	if err := r.ParseMultipartForm(media.MaxTotalUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data image or PDF upload (max 40 MiB)")
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	var files []media.InputFile
	for _, fieldName := range []string{"files", "file", "image", "document"} {
		for _, fh := range r.MultipartForm.File[fieldName] {
			f, err := fh.Open()
			if err != nil {
				writeError(w, http.StatusBadRequest, "failed to read uploaded file")
				return
			}
			data, readErr := io.ReadAll(io.LimitReader(f, media.MaxSingleFileBytes+1))
			_ = f.Close()
			if readErr != nil {
				writeError(w, http.StatusBadRequest, "failed to read uploaded file bytes")
				return
			}
			if len(data) > media.MaxSingleFileBytes {
				writeError(w, http.StatusBadRequest, "file exceeds 20 MiB per-file limit")
				return
			}
			files = append(files, media.InputFile{
				Name:     fh.Filename,
				MIMEType: fh.Header.Get("Content-Type"),
				Data:     data,
			})
		}
	}

	// Browser-rasterized PDF pages sent alongside or instead of raw PDF.
	for _, fh := range r.MultipartForm.File["rendered_pages"] {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, media.MaxSingleFileBytes+1))
		_ = f.Close()
		if readErr == nil && len(data) > 0 && len(data) <= media.MaxSingleFileBytes {
			files = append(files, media.InputFile{
				Name:         fh.Filename,
				MIMEType:     fh.Header.Get("Content-Type"),
				Data:         data,
				RenderedPage: true,
			})
		}
	}

	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "upload at least one PNG, JPG, HEIF/HEIC, TIFF, or PDF file")
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT name FROM categories ORDER BY sort_order ASC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load categories")
		return
	}
	var catNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			catNames = append(catNames, name)
		}
	}
	_ = rows.Close()

	res, err := s.lookup.ExtractFromMedia(r.Context(), files, catNames)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unsupported file") || strings.Contains(msg, "decode ") || strings.Contains(msg, "exceeds") || strings.Contains(msg, "no image") {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		writeError(w, http.StatusBadGateway, msg)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
