package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cs2-webcam-delay/internal/config"
	"cs2-webcam-delay/internal/delay"
	"cs2-webcam-delay/internal/models"
	"cs2-webcam-delay/internal/services"
	"cs2-webcam-delay/internal/srs"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/gorilla/sessions"
)

const sessionName = "cs2-webcam-delay-session"

type Server struct {
	cfg       config.Config
	store     *services.Store
	srsClient *srs.Client
	delay     *delay.Service
	templates *template.Template
	sessions  *sessions.CookieStore
}

type templateData struct {
	Title          string
	Error          string
	AdminEmail     string
	Matches        []models.Match
	Match          *models.Match
	Player         *models.Player
	PublicHTTPBase string
	PublicRTMPBase string
	DefaultDelay   int
	StatusAPIPath  string
}

func NewServer(cfg config.Config, store *services.Store, srsClient *srs.Client) *Server {
	templates := template.Must(template.ParseGlob("web/templates/*.html"))
	sessionStore := sessions.NewCookieStore([]byte(cfg.SessionKey))
	sessionStore.Options = &sessions.Options{
		Path:     "/",
		HttpOnly: true,
		MaxAge:   86400 * 7,
		SameSite: http.SameSiteLaxMode,
	}

	return &Server{
		cfg:       cfg,
		store:     store,
		srsClient: srsClient,
		delay:     delay.New(cfg.HLSRoot),
		templates: templates,
		sessions:  sessionStore,
	}
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Logger, middleware.Recoverer)

	fileServer := http.FileServer(http.Dir("web/static"))
	r.Handle("/static/*", http.StripPrefix("/static/", fileServer))

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/matches", http.StatusFound)
	})
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	r.Get("/live/{streamKey}.m3u8", s.handleLivePlaylist)
	r.Get("/live/{streamKey}/{segmentFile}", s.handleLiveSegment)
	r.Get("/delay/{streamKey}.m3u8", s.handleDelayPlaylist)
	r.Get("/delay/{streamKey}/{segmentFile}", s.handleDelaySegment)
	r.Post("/hooks/srs/on_publish", s.handlePublishHook)

	r.Group(func(admin chi.Router) {
		admin.Get("/admin/login", s.handleLoginPage)
		admin.Post("/admin/login", s.handleLogin)
	})

	r.Group(func(admin chi.Router) {
		admin.Use(s.requireAdmin)
		admin.Post("/admin/logout", s.handleLogout)
		admin.Get("/admin/matches", s.handleMatches)
		admin.Get("/admin/matches/new", s.handleNewMatchPage)
		admin.Post("/admin/matches", s.handleCreateMatch)
		admin.Get("/admin/matches/{id}", s.handleMatchPage)
		admin.Post("/admin/matches/{id}", s.handleUpdateMatch)
		admin.Post("/admin/matches/{id}/delete", s.handleDeleteMatch)
		admin.Post("/admin/matches/{id}/players", s.handleCreatePlayer)
		admin.Post("/admin/players/{id}", s.handleUpdatePlayer)
		admin.Post("/admin/players/{id}/delete", s.handleDeletePlayer)
		admin.Post("/admin/players/{id}/regenerate-key", s.handleRegeneratePlayerKey)
		admin.Get("/api/matches/{id}/status", s.handleMatchStatus)
	})

	return r
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.isAuthenticated(r) {
		http.Redirect(w, r, "/admin/matches", http.StatusFound)
		return
	}
	s.render(w, "login.html", templateData{Title: "Admin login"})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	admin, err := s.store.AuthenticateAdmin(email, password)
	if err != nil {
		s.render(w, "login.html", templateData{Title: "Admin login", Error: "Hibás e-mail vagy jelszó"})
		return
	}

	session, _ := s.sessions.Get(r, sessionName)
	session.Values["admin_id"] = admin.ID
	session.Values["admin_email"] = admin.Email
	if err := session.Save(r, w); err != nil {
		http.Error(w, "session save failed", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/admin/matches", http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session, _ := s.sessions.Get(r, sessionName)
	session.Options.MaxAge = -1
	_ = session.Save(r, w)
	http.Redirect(w, r, "/admin/login", http.StatusFound)
}

func (s *Server) handleMatches(w http.ResponseWriter, r *http.Request) {
	matches, err := s.store.ListMatches()
	if err != nil {
		http.Error(w, "failed to list matches", http.StatusInternalServerError)
		return
	}

	s.render(w, "matches.html", templateData{
		Title:        "Meccsek",
		Matches:      matches,
		AdminEmail:   s.currentAdminEmail(r),
		DefaultDelay: s.cfg.DefaultDelaySeconds,
	})
}

func (s *Server) handleNewMatchPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "match_new.html", templateData{
		Title:        "Új meccs",
		AdminEmail:   s.currentAdminEmail(r),
		DefaultDelay: s.cfg.DefaultDelaySeconds,
	})
}

func (s *Server) handleCreateMatch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	delaySeconds := parseInt(r.FormValue("gotv_delay_seconds"), s.cfg.DefaultDelaySeconds)
	playerCount := parseInt(r.FormValue("player_count"), 0)
	if name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}

	id, err := s.store.CreateMatch(name, delaySeconds)
	if err != nil {
		http.Error(w, "failed to create match", http.StatusInternalServerError)
		return
	}

	for i := 1; i <= playerCount; i++ {
		displayName := fmt.Sprintf("Player %d", i)
		if _, err := s.store.CreatePlayer(id, displayName, "", i, false); err != nil {
			http.Error(w, "failed to create initial players", http.StatusInternalServerError)
			return
		}
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", id), http.StatusFound)
}

func (s *Server) handleMatchPage(w http.ResponseWriter, r *http.Request) {
	matchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	match, err := s.store.GetMatch(matchID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "failed to load match", http.StatusInternalServerError)
		return
	}

	s.render(w, "match_edit.html", templateData{
		Title:          match.Name,
		Match:          match,
		AdminEmail:     s.currentAdminEmail(r),
		PublicHTTPBase: s.cfg.PublicHTTPBaseURL,
		PublicRTMPBase: s.cfg.PublicRTMPBaseURL,
		StatusAPIPath:  fmt.Sprintf("/api/matches/%d/status", match.ID),
	})
}

func (s *Server) handleUpdateMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	delaySeconds := parseInt(r.FormValue("gotv_delay_seconds"), s.cfg.DefaultDelaySeconds)
	if name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}

	if err := s.store.UpdateMatch(matchID, name, delaySeconds); err != nil {
		http.Error(w, "failed to update match", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", matchID), http.StatusFound)
}

func (s *Server) handleDeleteMatch(w http.ResponseWriter, r *http.Request) {
	matchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if err := s.store.DeleteMatch(matchID); err != nil {
		http.Error(w, "failed to delete match", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/matches", http.StatusFound)
}

func (s *Server) handleCreatePlayer(w http.ResponseWriter, r *http.Request) {
	matchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	displayName := strings.TrimSpace(r.FormValue("display_name"))
	teamName := strings.TrimSpace(r.FormValue("team_name"))
	sortOrder := parseInt(r.FormValue("sort_order"), 0)
	isActive := r.FormValue("is_active") == "on"

	if displayName == "" {
		http.Error(w, "display_name is required", http.StatusBadRequest)
		return
	}

	if _, err := s.store.CreatePlayer(matchID, displayName, teamName, sortOrder, isActive); err != nil {
		http.Error(w, "failed to create player", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", matchID), http.StatusFound)
}

func (s *Server) handleUpdatePlayer(w http.ResponseWriter, r *http.Request) {
	playerID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	player, err := s.store.GetPlayerByID(playerID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	displayName := strings.TrimSpace(r.FormValue("display_name"))
	teamName := strings.TrimSpace(r.FormValue("team_name"))
	sortOrder := parseInt(r.FormValue("sort_order"), player.SortOrder)
	isActive := r.FormValue("is_active") == "on"

	if err := s.store.UpdatePlayer(playerID, displayName, teamName, sortOrder, isActive); err != nil {
		http.Error(w, "failed to update player", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", player.MatchID), http.StatusFound)
}

func (s *Server) handleDeletePlayer(w http.ResponseWriter, r *http.Request) {
	playerID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	player, err := s.store.GetPlayerByID(playerID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if err := s.store.DeletePlayer(playerID); err != nil {
		http.Error(w, "failed to delete player", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", player.MatchID), http.StatusFound)
}

func (s *Server) handleRegeneratePlayerKey(w http.ResponseWriter, r *http.Request) {
	playerID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	player, err := s.store.GetPlayerByID(playerID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if _, err := s.store.RegenerateStreamKey(playerID, player.DisplayName); err != nil {
		http.Error(w, "failed to regenerate stream key", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/admin/matches/%d", player.MatchID), http.StatusFound)
}

func (s *Server) handleMatchStatus(w http.ResponseWriter, r *http.Request) {
	matchID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	players, err := s.store.ListPlayersByMatch(matchID)
	if err != nil {
		http.Error(w, "failed to load players", http.StatusInternalServerError)
		return
	}

	streamStatuses, err := s.srsClient.StreamStatuses()
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to query SRS: %v", err), http.StatusBadGateway)
		return
	}

	type item struct {
		PlayerID  int64  `json:"player_id"`
		StreamKey string `json:"stream_key"`
		Status    string `json:"status"`
		IsActive  bool   `json:"is_active"`
	}

	response := struct {
		Items []item `json:"items"`
	}{}

	for _, player := range players {
		status := "OFFLINE"
		if streamStatuses[player.StreamKey] {
			status = "ONLINE"
		}
		response.Items = append(response.Items, item{
			PlayerID:  player.ID,
			StreamKey: player.StreamKey,
			Status:    status,
			IsActive:  player.IsActive,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func (s *Server) handleDelayPlaylist(w http.ResponseWriter, r *http.Request) {
	streamKey := chi.URLParam(r, "streamKey")
	player, match, err := s.store.GetPlayerByStreamKey(streamKey)
	if err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A delayed stream nem található. Ellenőrizd a stream key értékét.")
		return
	}
	if !player.IsActive {
		s.writeStreamMessage(w, http.StatusForbidden, "Ez a stream jelenleg inaktív az admin felületen.")
		return
	}

	playlist, err := s.delay.BuildDelayedPlaylist(streamKey, match.GOTVDelaySeconds)
	if err != nil {
		status := http.StatusServiceUnavailable
		message := "A delayed stream jelenleg nem elérhető."
		switch {
		case errors.Is(err, delay.ErrNoSegments):
			message = "Még nincs HLS szegmens ehhez a streamhez. Lehet, hogy a játékos még nem streamel."
		case errors.Is(err, delay.ErrNotEnoughBuffered), errors.Is(err, delay.ErrDelayedWindowEmpty), errors.Is(err, delay.ErrPlaylistNotReady):
			message = fmt.Sprintf("A delayed stream még nem áll készen. Legalább %d másodpercnyi stabil bejövő stream szükséges.", match.GOTVDelaySeconds)
		default:
			message = "A delayed stream hibára futott. Ellenőrizd, hogy a játékos aktívan streamel-e H.264 + keyframe 2 beállítással."
		}
		s.writeStreamMessage(w, status, message)
		return
	}

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(playlist))
}

func (s *Server) handleLivePlaylist(w http.ResponseWriter, r *http.Request) {
	streamKey := chi.URLParam(r, "streamKey")
	player, _, err := s.store.GetPlayerByStreamKey(streamKey)
	if err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A realtime stream nem található. Ellenőrizd a stream key értékét.")
		return
	}
	if !player.IsActive {
		s.writeStreamMessage(w, http.StatusForbidden, "Ez a realtime stream jelenleg inaktív az admin felületen.")
		return
	}

	playlistPath := s.delay.PlaylistPath(streamKey)
	content, err := os.ReadFile(playlistPath)
	if err != nil {
		s.writeStreamMessage(w, http.StatusServiceUnavailable, "A realtime stream jelenleg nem elérhető. Ellenőrizd, hogy a játékos streamel-e és van-e kép a forrásban.")
		return
	}

	rewritten := rewritePlaylistSegments(string(content), streamKey, "/live")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(rewritten))
}

func (s *Server) handleLiveSegment(w http.ResponseWriter, r *http.Request) {
	streamKey := chi.URLParam(r, "streamKey")
	segmentFile := filepath.Base(chi.URLParam(r, "segmentFile"))
	if !strings.HasPrefix(segmentFile, streamKey) {
		s.writeStreamMessage(w, http.StatusNotFound, "A kért realtime szegmens nem található.")
		return
	}

	player, _, err := s.store.GetPlayerByStreamKey(streamKey)
	if err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A realtime stream nem található.")
		return
	}
	if !player.IsActive {
		s.writeStreamMessage(w, http.StatusForbidden, "Ez a realtime stream jelenleg inaktív az admin felületen.")
		return
	}

	segmentPath := s.delay.SegmentPath(segmentFile)
	if _, err := os.Stat(segmentPath); err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A realtime szegmens még nem készült el vagy már nem érhető el.")
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=30")
	http.ServeFile(w, r, segmentPath)
}

func (s *Server) handleDelaySegment(w http.ResponseWriter, r *http.Request) {
	streamKey := chi.URLParam(r, "streamKey")
	segmentFile := filepath.Base(chi.URLParam(r, "segmentFile"))
	if !strings.HasPrefix(segmentFile, streamKey) {
		s.writeStreamMessage(w, http.StatusNotFound, "A kért delayed szegmens nem található.")
		return
	}

	if _, _, err := s.store.GetPlayerByStreamKey(streamKey); err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A delayed stream nem található.")
		return
	}

	segmentPath := s.delay.SegmentPath(segmentFile)
	if _, err := os.Stat(segmentPath); err != nil {
		s.writeStreamMessage(w, http.StatusNotFound, "A delayed szegmens már nem érhető el vagy még nem készült el.")
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=60")
	http.ServeFile(w, r, segmentPath)
}

func (s *Server) handlePublishHook(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.EnablePublishHook {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`0`))
		return
	}

	streamKey := strings.TrimSpace(r.URL.Query().Get("stream"))
	if streamKey == "" {
		streamKey = strings.TrimSpace(r.FormValue("stream"))
	}
	if streamKey == "" {
		http.Error(w, "missing stream", http.StatusBadRequest)
		return
	}

	player, _, err := s.store.GetPlayerByStreamKey(streamKey)
	if err != nil || !player.IsActive {
		http.Error(w, "publish denied", http.StatusForbidden)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`0`))
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthenticated(r) {
			http.Redirect(w, r, "/admin/login", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	session, _ := s.sessions.Get(r, sessionName)
	_, ok := session.Values["admin_id"]
	return ok
}

func (s *Server) currentAdminEmail(r *http.Request) string {
	session, _ := s.sessions.Get(r, sessionName)
	if email, ok := session.Values["admin_email"].(string); ok {
		return email
	}
	return ""
}

func (s *Server) render(w http.ResponseWriter, name string, data templateData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.templates.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func parseInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func (s *Server) writeStreamMessage(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(message + "\n"))
}

func rewritePlaylistSegments(content, streamKey, prefix string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines[i] = fmt.Sprintf("%s/%s/%s", prefix, streamKey, filepath.Base(trimmed))
	}
	return strings.Join(lines, "\n")
}
