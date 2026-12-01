package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/i18n"
	"github.com/noderunner/bingle/internal/session"
)

// requestLanguage: the account's choice, else the browser's (ADR 0141). Mail to
// an address the request sets up is in it.
func requestLanguage(r *http.Request) string {
	chosen := ""
	if p, ok := auth.From(r.Context()); ok && p.Account != nil {
		chosen = p.Account.Language
	}
	return i18n.ForRequest(r, chosen)
}

// The reader's wishes for chat translation travel in the context (ADR 0143).
func withReader(r *http.Request) context.Context {
	return session.WithReader(r.Context(), session.Reader{Lang: requestLanguage(r), Translate: auth.TranslateWanted(r)})
}

// keepsTranslation passes a translation event only to a reader of its language
// (lang "" reads chat as written).
func keepsTranslation(ev session.Event, lang string) bool {
	if ev.Type != "chat_translation" && ev.Type != "dm-translation" {
		return true
	}
	d, ok := ev.Data.(session.ChatTranslationEventData)
	return ok && lang != "" && d.Lang == lang
}

// clientIP is what the rate limiters count against. Forwarding headers are
// believed only when the operator says there is a proxy (BINGLE_TRUST_PROXY);
// otherwise anyone could claim any address. Behind a proxy that is not declared,
// every request shares one address, and the first visitor to trip a limit trips
// it for everybody.
func (h *handlers) clientIP(r *http.Request) string {
	return h.transport.PeerIP(r)
}

// handleNotifyConfig gives the sender address so that players can whitelist it.
// It must reveal no secrets.
func (h *handlers) handleNotifyConfig(w http.ResponseWriter, r *http.Request) {
	from, on := h.mgr.NotifyFrom()
	if !on {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "from": from})
}

type contactRequest struct {
	Address       string `json:"address"`
	ContactID     int64  `json:"contact_id"`
	ContactSecret string `json:"contact_secret"`
}

// handleSaveContact mails a confirmation link, and nothing else is mailed before
// it is followed. Without contact_id and contact_secret it makes a new contact
// and returns its secret, once; with them it changes that contact's address. The
// address is never returned.
func (h *handlers) handleSaveContact(w http.ResponseWriter, r *http.Request) {
	var req contactRequest
	if !decodeBody(w, r, &req) {
		return
	}
	info, err := h.mgr.SaveContact(r.Context(), h.clientIP(r), requestLanguage(r), req.Address, req.ContactID, req.ContactSecret)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, info)
}

func (h *handlers) handleContactStatus(w http.ResponseWriter, r *http.Request) {
	var req contactRequest
	if !decodeBody(w, r, &req) {
		return
	}
	info, err := h.mgr.ContactStatus(r.Context(), requestLanguage(r), req.ContactID, req.ContactSecret)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, info)
}

func (h *handlers) handleContactResend(w http.ResponseWriter, r *http.Request) {
	var req contactRequest
	if !decodeBody(w, r, &req) {
		return
	}
	info, err := h.mgr.ResendConfirmation(r.Context(), h.clientIP(r), requestLanguage(r), req.ContactID, req.ContactSecret)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// handleContactForget also deletes every game setting that used the address.
func (h *handlers) handleContactForget(w http.ResponseWriter, r *http.Request) {
	var req contactRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.mgr.ForgetContact(r.Context(), req.ContactID, req.ContactSecret); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleGetGameNotify is for the seat's owner.
func (h *handlers) handleGetGameNotify(w http.ResponseWriter, r *http.Request) {
	got, err := h.mgr.GameNotify(r.Context(), chi.URLParam(r, "code"), r.URL.Query().Get("player_name"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, got)
}

// gameNotifyRequest is PUT /games/{code}/notify's body.
type gameNotifyRequest struct {
	PlayerName    string `json:"player_name"`
	ContactID     int64  `json:"contact_id"`
	ContactSecret string `json:"contact_secret"`
	Enabled       bool   `json:"enabled"`
	AwayMinutes   int    `json:"away_minutes"`
}

// handleSetGameNotify is for the seat's owner. Switching turn mail on needs a
// verified contact the caller owns.
func (h *handlers) handleSetGameNotify(w http.ResponseWriter, r *http.Request) {
	var req gameNotifyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := checkName(req.PlayerName); err != nil {
		writeError(w, err)
		return
	}
	got, err := h.mgr.SetGameNotify(r.Context(), chi.URLParam(r, "code"), req.PlayerName, req.ContactID, req.ContactSecret, req.Enabled, req.AwayMinutes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}
