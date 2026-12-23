package httpapi

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	// LogsVersionHeader identifies the independent log-export contract version.
	LogsVersionHeader = "X-Mobile-Use-Logs-Version"
	// LogsExportVersion is the supported value of LogsVersionHeader.
	LogsExportVersion = "1"

	// CodeLogsVersionMismatch rejects requests carrying a missing or unsupported logs version header.
	CodeLogsVersionMismatch = "logs_version_mismatch"
	// CodeLogsUnavailable reports that the service was started without -log-file persistence.
	CodeLogsUnavailable = "logs_unavailable"
	// CodeLogsExportBusy rejects overlapping log-export requests.
	CodeLogsExportBusy = "logs_export_busy"

	logsExportMaxBodyBytes = 1024
	logsExportTimeout      = 15 * time.Second
)

func decodeEmptyObject(body []byte) *protocol.APIError {
	if len(bytes.TrimSpace(body)) == 0 {
		return protocol.Invalid("导出请求必须是空 JSON 对象 {}")
	}
	var fields map[string]jsontext.Value
	if err := jsonv2.Unmarshal(body, &fields); err != nil || fields == nil || len(fields) != 0 {
		return protocol.Invalid("导出请求必须是空 JSON 对象 {}")
	}
	return nil
}

// logsExport streams the fixed 5-file rotating log whitelist and manifest.json
// as a Deflate ZIP without taking a device work position, renewing any lease or
// blocking STOP.
func (s *Server) logsExport(w http.ResponseWriter, r *http.Request, _ string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get(LogsVersionHeader) != LogsExportVersion {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusConflict, CodeLogsVersionMismatch, "日志导出版本不匹配"))
		return
	}
	body, ok := readBodyCtx(w, r, logsExportMaxBodyBytes)
	if !ok {
		return
	}
	if apiErr := decodeEmptyObject(body); apiErr != nil {
		writeAPIErrorCtx(w, r, apiErr)
		return
	}
	if s.cfg.LogDir == "" {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusConflict, CodeLogsUnavailable, "未配置日志落盘目录"))
		return
	}
	if !s.logsExporting.CompareAndSwap(false, true) {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusConflict, CodeLogsExportBusy, "日志导出正在进行"))
		return
	}
	defer s.logsExporting.Store(false)

	if s.shutdownCtx.Err() != nil || r.Context().Err() != nil {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusServiceUnavailable, protocol.CodeDeviceUnavailable, "日志导出已中止"))
		return
	}

	exportCtx, exportCancel := context.WithTimeout(r.Context(), logsExportTimeout)
	stopShutdown := context.AfterFunc(s.shutdownCtx, exportCancel)
	defer stopShutdown()
	defer exportCancel()

	if s.shutdownCtx.Err() != nil || exportCtx.Err() != nil {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusServiceUnavailable, protocol.CodeDeviceUnavailable, "日志导出已中止"))
		return
	}

	controller := http.NewResponseController(w)
	deadline, _ := exportCtx.Deadline()
	if err := controller.SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeAPIErrorCtx(w, r, protocol.NewError(http.StatusServiceUnavailable, CodeLogsUnavailable, "日志导出传输不可用"))
		return
	}
	// LIFO: finishCancellation runs first so the AfterFunc cannot race the
	// deadline reset that protects Keep-Alive connection reuse.
	defer controller.SetWriteDeadline(time.Time{})
	finishCancellation := evidenceWriteCancellation(exportCtx, controller)
	defer finishCancellation()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="mobile-use-logs.zip"`)
	w.WriteHeader(http.StatusOK)

	meta := eventlog.ExportManifestMeta{
		ExportedAt:        time.Now().UTC(),
		Source:            "service_http",
		ReleaseVersion:    s.cfg.ReleaseVersion,
		ContractVersion:   protocol.ContractVersion,
		LiveSnapshot:      true,
		ServiceInstanceID: s.cfg.ServiceInstanceID,
		SourceCommit:      s.cfg.SourceCommit,
		ServiceDropped:    s.log.Lost(),
	}
	if err := eventlog.ExportZIP(exportCtx, w, s.cfg.LogDir, meta); err != nil {
		if info := logInfoFromContext(r.Context()); info != nil {
			info.code = "logs_export_failed"
		}
		panic(http.ErrAbortHandler)
	}
}
