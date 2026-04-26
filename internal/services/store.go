package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"cs2-webcam-delay/internal/models"

	"golang.org/x/crypto/bcrypt"
)

var slugCleaner = regexp.MustCompile(`[^a-z0-9]+`)

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) EnsureAdmin(email, password string) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins WHERE email = ?`, email).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	now := nowUTC()
	_, err = s.db.Exec(`INSERT INTO admins (email, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?)`, email, string(hash), now, now)
	return err
}

func (s *Store) AuthenticateAdmin(email, password string) (*models.Admin, error) {
	admin := &models.Admin{}
	err := s.db.QueryRow(`SELECT id, email, password_hash, created_at, updated_at FROM admins WHERE email = ?`, email).
		Scan(&admin.ID, &admin.Email, &admin.PasswordHash, &admin.CreatedAt, &admin.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("invalid credentials")
		}
		return nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)); err != nil {
		return nil, errors.New("invalid credentials")
	}

	return admin, nil
}

func (s *Store) ListMatches() ([]models.Match, error) {
	rows, err := s.db.Query(`SELECT id, name, slug, gotv_delay_seconds, created_at, updated_at FROM matches ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches []models.Match
	for rows.Next() {
		var item models.Match
		if err := rows.Scan(&item.ID, &item.Name, &item.Slug, &item.GOTVDelaySeconds, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		matches = append(matches, item)
	}
	return matches, rows.Err()
}

func (s *Store) CreateMatch(name string, gotvDelaySeconds int) (int64, error) {
	now := nowUTC()
	slug := slugify(name)

	for i := 1; ; i++ {
		var count int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM matches WHERE slug = ?`, slug).Scan(&count); err != nil {
			return 0, err
		}
		if count == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", slugify(name), i)
	}

	result, err := s.db.Exec(
		`INSERT INTO matches (name, slug, gotv_delay_seconds, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		name, slug, gotvDelaySeconds, now, now,
	)
	if err != nil {
		return 0, err
	}

	return result.LastInsertId()
}

func (s *Store) UpdateMatch(id int64, name string, gotvDelaySeconds int) error {
	now := nowUTC()
	_, err := s.db.Exec(`UPDATE matches SET name = ?, gotv_delay_seconds = ?, updated_at = ? WHERE id = ?`, name, gotvDelaySeconds, now, id)
	return err
}

func (s *Store) DeleteMatch(id int64) error {
	_, err := s.db.Exec(`DELETE FROM matches WHERE id = ?`, id)
	return err
}

func (s *Store) GetMatch(id int64) (*models.Match, error) {
	match := &models.Match{}
	err := s.db.QueryRow(`SELECT id, name, slug, gotv_delay_seconds, created_at, updated_at FROM matches WHERE id = ?`, id).
		Scan(&match.ID, &match.Name, &match.Slug, &match.GOTVDelaySeconds, &match.CreatedAt, &match.UpdatedAt)
	if err != nil {
		return nil, err
	}

	players, err := s.ListPlayersByMatch(id)
	if err != nil {
		return nil, err
	}
	match.Players = players
	return match, nil
}

func (s *Store) ListPlayersByMatch(matchID int64) ([]models.Player, error) {
	rows, err := s.db.Query(`
		SELECT id, match_id, display_name, COALESCE(team_name, ''), stream_key, sort_order, is_active, created_at, updated_at
		FROM players WHERE match_id = ? ORDER BY sort_order ASC, id ASC
	`, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var players []models.Player
	for rows.Next() {
		var item models.Player
		var active int
		if err := rows.Scan(&item.ID, &item.MatchID, &item.DisplayName, &item.TeamName, &item.StreamKey, &item.SortOrder, &active, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.IsActive = active == 1
		players = append(players, item)
	}
	return players, rows.Err()
}

func (s *Store) CreatePlayer(matchID int64, displayName, teamName string, sortOrder int, isActive bool) (int64, error) {
	now := nowUTC()
	streamKey, err := generateStreamKey(displayName)
	if err != nil {
		return 0, err
	}

	result, err := s.db.Exec(`
		INSERT INTO players (match_id, display_name, team_name, stream_key, sort_order, is_active, created_at, updated_at)
		VALUES (?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?)
	`, matchID, displayName, teamName, streamKey, sortOrder, boolToInt(isActive), now, now)
	if err != nil {
		return 0, err
	}

	return result.LastInsertId()
}

func (s *Store) UpdatePlayer(id int64, displayName, teamName string, sortOrder int, isActive bool) error {
	now := nowUTC()
	_, err := s.db.Exec(`
		UPDATE players SET display_name = ?, team_name = NULLIF(?, ''), sort_order = ?, is_active = ?, updated_at = ? WHERE id = ?
	`, displayName, teamName, sortOrder, boolToInt(isActive), now, id)
	return err
}

func (s *Store) DeletePlayer(id int64) error {
	_, err := s.db.Exec(`DELETE FROM players WHERE id = ?`, id)
	return err
}

func (s *Store) RegenerateStreamKey(id int64, displayName string) (string, error) {
	streamKey, err := generateStreamKey(displayName)
	if err != nil {
		return "", err
	}

	now := nowUTC()
	_, err = s.db.Exec(`UPDATE players SET stream_key = ?, updated_at = ? WHERE id = ?`, streamKey, now, id)
	if err != nil {
		return "", err
	}

	return streamKey, nil
}

func (s *Store) GetPlayerByID(id int64) (*models.Player, error) {
	player := &models.Player{}
	var active int
	err := s.db.QueryRow(`
		SELECT id, match_id, display_name, COALESCE(team_name, ''), stream_key, sort_order, is_active, created_at, updated_at
		FROM players WHERE id = ?
	`, id).Scan(&player.ID, &player.MatchID, &player.DisplayName, &player.TeamName, &player.StreamKey, &player.SortOrder, &active, &player.CreatedAt, &player.UpdatedAt)
	if err != nil {
		return nil, err
	}
	player.IsActive = active == 1
	return player, nil
}

func (s *Store) GetPlayerByStreamKey(streamKey string) (*models.Player, *models.Match, error) {
	player := &models.Player{}
	match := &models.Match{}
	var active int

	err := s.db.QueryRow(`
		SELECT
			p.id, p.match_id, p.display_name, COALESCE(p.team_name, ''), p.stream_key, p.sort_order, p.is_active, p.created_at, p.updated_at,
			m.id, m.name, m.slug, m.gotv_delay_seconds, m.created_at, m.updated_at
		FROM players p
		JOIN matches m ON m.id = p.match_id
		WHERE p.stream_key = ?
	`, streamKey).Scan(
		&player.ID, &player.MatchID, &player.DisplayName, &player.TeamName, &player.StreamKey, &player.SortOrder, &active, &player.CreatedAt, &player.UpdatedAt,
		&match.ID, &match.Name, &match.Slug, &match.GOTVDelaySeconds, &match.CreatedAt, &match.UpdatedAt,
	)
	if err != nil {
		return nil, nil, err
	}

	player.IsActive = active == 1
	return player, match, nil
}

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = slugCleaner.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-")
	if value == "" {
		return "match"
	}
	return value
}

func generateStreamKey(seed string) (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}

	prefix := slugify(seed)
	if prefix == "" {
		prefix = "player"
	}
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(random)), nil
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
