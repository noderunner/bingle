package api

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // coturn's REST credentials are defined as HMAC-SHA1
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/session/presence"
)

// RTCConfig describes the network helpers voice chat uses: STUN servers, which
// let two browsers find the address they can be reached on, and optionally a
// TURN relay (coturn) for networks that block direct connections.
type RTCConfig struct {
	Stun       []string
	TurnURLs   []string
	TurnSecret string
	// TurnTTL is how long the credentials handed out for the relay last.
	TurnTTL time.Duration
}

// iceServer is one entry of RTCPeerConnection's iceServers: STUN servers
// with no credentials, or a TURN relay with credentials that expire.
type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// iceServers makes TURN credentials by coturn's "use-auth-secret" scheme: the
// user name is the expiry time, the password its HMAC-SHA1 under the shared
// secret, so the relay needs no list of users and the credentials expire by
// themselves.
func (c RTCConfig) iceServers(now time.Time) []iceServer {
	out := []iceServer{}
	if len(c.Stun) > 0 {
		out = append(out, iceServer{URLs: c.Stun})
	}
	if len(c.TurnURLs) > 0 && c.TurnSecret != "" {
		ttl := c.TurnTTL
		if ttl <= 0 {
			ttl = 6 * time.Hour
		}
		user := fmt.Sprintf("%d:bingle", now.Add(ttl).Unix())
		mac := hmac.New(sha1.New, []byte(c.TurnSecret))
		mac.Write([]byte(user))
		out = append(out, iceServer{URLs: c.TurnURLs, Username: user, Credential: base64.StdEncoding.EncodeToString(mac.Sum(nil))})
	}
	return out
}

// rtcConfigResponse is GET /rtc/config's answer.
type rtcConfigResponse struct {
	// IceServers are for RTCPeerConnection's iceServers, the same for a
	// game's call and a call between friends. It may be empty.
	IceServers []iceServer `json:"ice_servers"`
}

// voicePeersResponse is the answer of GET and POST /games/{code}/voice: the
// seats in the call, by seat.
type voicePeersResponse struct {
	Peers []presence.VoicePeer `json:"peers"`
}

// WithRTC sets the STUN/TURN settings voice chat clients are given.
func WithRTC(c RTCConfig) Option {
	return func(h *handlers) { h.rtc = c }
}

// handleRTCConfig is not to be stored: the TURN credentials are time-limited.
func (h *handlers) handleRTCConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, rtcConfigResponse{IceServers: h.rtc.iceServers(time.Now())})
}

func (h *handlers) handleGetVoice(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, voicePeersResponse{Peers: h.mgr.Presence().VoicePeers(chi.URLParam(r, "code"))})
}

// voiceRequest is POST /games/{code}/voice's body: the seat of PlayerName
// joins the call, or renews its place in it, with Active; leaves it without.
// A place lapses 45 seconds after it was last renewed: the page renews it
// every 15.
type voiceRequest struct {
	PlayerName string `json:"player_name"`
	Active     bool   `json:"active"`
}

func (h *handlers) handlePostVoice(w http.ResponseWriter, r *http.Request) {
	var req voiceRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := checkName(req.PlayerName); err != nil {
		writeError(w, err)
		return
	}
	peers, err := h.mgr.Presence().SetVoice(r.Context(), chi.URLParam(r, "code"), req.PlayerName, req.Active)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, voicePeersResponse{Peers: peers})
}

// signalRequest is POST /games/{code}/voice/signal's body: one WebRTC
// message from the seat of PlayerName to the seat To, both in the call.
type signalRequest struct {
	PlayerName string `json:"player_name"`
	To         int    `json:"to"`
	Kind       string `json:"kind"` // "offer", "answer", "ice" or "retry"
	// Data is passed on unread: JSON of at most 16 KB, not null.
	Data json.RawMessage `json:"data"`
}

func (h *handlers) handlePostVoiceSignal(w http.ResponseWriter, r *http.Request) {
	var req signalRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := checkName(req.PlayerName); err != nil {
		writeError(w, err)
		return
	}
	if err := h.mgr.Presence().SignalVoice(r.Context(), chi.URLParam(r, "code"), req.PlayerName, req.To, req.Kind, req.Data); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}
