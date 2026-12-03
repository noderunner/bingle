package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/botreport/runner"
)

// WithBotReports mounts the bot reports (/bot-reports, ADR 0184) made by rm.
func WithBotReports(rm *runner.Manager) Option { return func(h *handlers) { h.botReports = rm } }

// botReportListResponse is GET /bot-reports' body.
type botReportListResponse struct {
	// BotReports has one entry for each game with a report kept, queued, running
	// or failed.
	BotReports []runner.Info `json:"bot_reports"`
}

// botReportResponse is GET /bot-reports/{game}'s body.
type botReportResponse struct {
	BotReport runner.Info `json:"bot_report"`
	// Report is the kept report, left out when there is none.
	Report *botreport.Report `json:"report,omitempty"`
	// Text is its numbers for a person to read, in English, without its
	// findings.
	Text string `json:"text,omitempty"`
}

func (h *handlers) handleBotReportList(w http.ResponseWriter, r *http.Request) {
	list, err := h.botReports.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botReportListResponse{BotReports: list})
}

func (h *handlers) handleBotReportGet(w http.ResponseWriter, r *http.Request) {
	rep, err := h.botReports.Get(r.Context(), chi.URLParam(r, "game"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botReportResponse{BotReport: rep.Info, Report: rep.Made, Text: rep.Text})
}

func (h *handlers) handleBotReportStart(w http.ResponseWriter, r *http.Request) {
	info, err := h.botReports.Start(r.Context(), chi.URLParam(r, "game"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, info)
}

func (h *handlers) handleBotReportStop(w http.ResponseWriter, r *http.Request) {
	if err := h.botReports.Stop(r.Context(), chi.URLParam(r, "game")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
