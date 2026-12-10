// Package web a beépített, helyi webes felületet és annak REST/WebSocket API-ját szolgálja ki.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"pathforge/internal/app"
	"pathforge/internal/config"
)

//go:embed ui
var uiFS embed.FS

// Server a helyi webes kiszolgáló.
type Server struct {
	app   *app.App
	http  *http.Server
	ln    net.Listener
	up    websocket.Upgrader
	mu    sync.Mutex
	conns map[*websocket.Conn]struct{}
}

// New létrehozza a webes kiszolgálót a megadott TCP porton.
func New(a *app.App, port int) (*Server, error) {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return nil, err
	}
	s := &Server{
		app: a,
		up: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				host, _, err := net.SplitHostPort(r.Host)
				if err != nil {
					host = r.Host
				}
				return host == "127.0.0.1" || host == "localhost" || host == "::1" || host == ""
			},
		},
		conns: map[*websocket.Conn]struct{}{},
	}
	mux := http.NewServeMux()
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			b, err := fs.ReadFile(sub, "index.html")
			if err != nil {
				http.Error(w, "a felület nem érhető el", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(b)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/name", s.handleName)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/files", s.handleFiles)
	mux.HandleFunc("/api/hint", s.handleHint)
	mux.HandleFunc("/api/games/host", s.handleHost)
	mux.HandleFunc("/api/games/join", s.handleJoin)
	mux.HandleFunc("/api/games/stop", s.handleStop)
	mux.HandleFunc("/api/games/download", s.handleDownload)
	mux.HandleFunc("/api/games/log", s.handleGameLog)
	mux.HandleFunc("/api/admin/login", s.handleAdminLogin)
	mux.HandleFunc("/api/admin/logout", s.handleAdminLogout)
	mux.HandleFunc("/api/network/start", s.handleNetworkStart)
	mux.HandleFunc("/api/admin/kick", s.handleKick)
	mux.HandleFunc("/api/admin/restart", s.handleRestart)
	mux.HandleFunc("/api/admin/role", s.handleRole)
	mux.HandleFunc("/api/admin/unblock", s.handleUnblock)
	mux.HandleFunc("/api/self/gameadmin", s.handleSelfGameAdmin)
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "version": config.Version})
	})
	mux.HandleFunc("/api/report.json", s.handleReportJSON)
	mux.HandleFunc("/api/report.md", s.handleReportMarkdown)
	mux.HandleFunc("/ws", s.handleWS)
	s.http = &http.Server{
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 8 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	var lastErr error
	for _, candidate := range []int{port, 8787, 0} {
		if candidate < 0 {
			continue
		}
		ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", candidate))
		if err != nil {
			lastErr = err
			continue
		}
		s.ln = ln
		break
	}
	if s.ln == nil {
		if lastErr == nil {
			lastErr = errors.New("nem sikerült webes portot nyitni")
		}
		return nil, lastErr
	}
	return s, nil
}

// Port a ténylegesen megnyitott webes port.
func (s *Server) Port() int {
	if s.ln == nil {
		return 0
	}
	return s.ln.Addr().(*net.TCPAddr).Port
}

// Start elindítja a kiszolgálást a háttérben.
func (s *Server) Start() {
	go func() {
		err := s.http.Serve(s.ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.app.Publish("toast", "web", "A webes felület leállt: "+err.Error())
		}
	}()
}

// Close lezárja a webes kiszolgálót és a WebSocket kapcsolatokat.
func (s *Server) Close() {
	_ = s.http.Close()
	s.mu.Lock()
	for c := range s.conns {
		_ = c.Close()
	}
	s.conns = map[*websocket.Conn]struct{}{}
	s.mu.Unlock()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self' ws://127.0.0.1:* ws://localhost:*")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) token(r *http.Request) string {
	if t := r.Header.Get("X-Admin-Token"); t != "" {
		return t
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}
	if c, err := r.Cookie("pf_admin"); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) isAdmin(r *http.Request) bool {
	return s.app.IsAdmin(s.token(r))
}

func decodeBody(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.app.Snapshot(s.token(r)))
}

// handleReportJSON a diagnosztikai jelentést JSON-ban adja vissza.
func (s *Server) handleReportJSON(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.app.Report(s.token(r)))
}

// handleReportMarkdown a jelentést olvasható Markdown szövegként adja vissza.
func (s *Server) handleReportMarkdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = io.WriteString(w, s.app.Report(s.token(r)).Markdown)
}

func (s *Server) handleName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.SetUsername(req.Name); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.app.Snapshot(s.token(r)))
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.app.Snapshot(s.token(r)).Chat)
	case http.MethodPost:
		var req struct {
			Text string `json:"text"`
		}
		if err := decodeBody(r, &req); err != nil {
			fail(w, http.StatusBadRequest, errors.New("érvénytelen üzenet"))
			return
		}
		msg, err := s.app.SendLocalChat(req.Text)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, msg)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.app.Files())
		return
	case http.MethodPost:
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		name = r.Header.Get("X-Filename")
	}
	if name == "" {
		fail(w, http.StatusBadRequest, errors.New("hiányzó fájlnév"))
		return
	}
	var size int64
	if cl := r.Header.Get("Content-Length"); cl != "" {
		size, _ = strconv.ParseInt(cl, 10, 64)
	}
	if size <= 0 {
		fail(w, http.StatusLengthRequired, errors.New("a feltöltéshez Content-Length szükséges"))
		return
	}
	if size > app.MaxFileSize {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("a fájl meghaladja a 4 GB-os korlátot"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, app.MaxFileSize+1)
	peer := r.URL.Query().Get("peer")
	var rec app.FileRecord
	var err error
	if peer != "" {
		rec, err = s.app.SendFileToPeer(peer, name, size, r.Body)
	} else {
		rec, err = s.app.SaveLocalUpload(name, size, r.Body)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleHint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Target string `json:"target"`
		Name   string `json:"name"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.AddHint(req.Target, req.Name); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

// handleGameLog a játék élő terminál-kimenetét adja vissza (utolsó sorok).
func (s *Server) handleGameLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		fail(w, http.StatusBadRequest, errors.New("hiányzó játék kulcs"))
		return
	}
	text, err := s.app.GameLog(key, 24000)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, text)
}

func (s *Server) handleHost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Key  string `json:"key"`
		Solo bool   `json:"solo"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	view, err := s.app.StartHost(req.Key, s.isAdmin(r), !req.Solo)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		HostID string `json:"host_id"`
		Game   string `json:"game"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	view, err := s.app.JoinGame(req.HostID, s.isAdmin(r))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.StopGame(req.Key, s.isAdmin(r)); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	job, err := s.app.StartDownload(req.Key)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	token, exp, err := s.app.AdminLogin(req.Key, clientIP(r))
	if err != nil {
		fail(w, http.StatusUnauthorized, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "pf_admin", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: exp,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token": token, "expires": exp.Unix(), "state": s.app.Snapshot(token),
	})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("nincs admin munkamenet"))
		return
	}
	s.app.AdminLogout(s.token(r))
	http.SetCookie(w, &http.Cookie{Name: "pf_admin", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

// handleNetworkStart bekapcsolja a hálózati fogadást. Erre akkor van szükség,
// ha a program passzív módban indult, mert a tűzfal nem engedte a portot.
// Nem kér és nem is ad rendszergazdai jogot: a Windows saját engedélykérése
// ettől függetlenül megjelenhet, de annak elutasítása nem állítja le a programot.
func (s *Server) handleNetworkStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.app.EnableNetwork(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "state": s.app.Snapshot(s.token(r)),
	})
}

func (s *Server) handleKick(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("admin jogosultság szükséges"))
		return
	}
	var req struct {
		PeerID string `json:"peer_id"`
		Reason string `json:"reason"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.Kick(req.PeerID, req.Reason); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("admin jogosultság szükséges"))
		return
	}
	if err := s.app.RestartRoom(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleRole(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("admin jogosultság szükséges"))
		return
	}
	var req struct {
		PeerID  string `json:"peer_id"`
		Enabled bool   `json:"enabled"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.SetGameAdmin(req.PeerID, req.Enabled); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleUnblock(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("admin jogosultság szükséges"))
		return
	}
	var req struct {
		PeerID string `json:"peer_id"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if err := s.app.Unblock(req.PeerID); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleSelfGameAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeBody(r, &req); err != nil {
		fail(w, http.StatusBadRequest, errors.New("érvénytelen kérés"))
		return
	}
	if req.Enabled && !s.isAdmin(r) {
		fail(w, http.StatusUnauthorized, errors.New("ehhez admin kulcs szükséges"))
		return
	}
	s.app.SetSelfGameAdmin(req.Enabled)
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	c, err := s.up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	var writeMu sync.Mutex
	send := func(v interface{}) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return c.WriteJSON(v)
	}
	_ = send(map[string]interface{}{"type": "state", "state": s.app.Snapshot(s.token(r))})
	events, unsub := s.app.Subscribe()
	defer func() {
		unsub()
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		_ = c.Close()
	}()
	go func() {
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				_ = c.Close()
				return
			}
		}
	}()
	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if err := send(map[string]interface{}{"type": "event", "event": ev}); err != nil {
				return
			}
			if ev.Type == "peers" || ev.Type == "state" || ev.Type == "games" || ev.Type == "download" {
				if err := send(map[string]interface{}{"type": "state", "state": s.app.Snapshot(s.token(r))}); err != nil {
					return
				}
			}
		case <-keep.C:
			writeMu.Lock()
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			err := c.WriteMessage(websocket.PingMessage, nil)
			writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// pump a WebSocket klienseknek szórja az eseményeket, ha nincs külön feliratkozás.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
