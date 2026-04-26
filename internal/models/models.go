package models

type Match struct {
	ID               int64
	Name             string
	Slug             string
	GOTVDelaySeconds int
	CreatedAt        string
	UpdatedAt        string
	Players          []Player
}

type Player struct {
	ID          int64
	MatchID     int64
	DisplayName string
	TeamName    string
	StreamKey   string
	SortOrder   int
	IsActive    bool
	CreatedAt   string
	UpdatedAt   string
}

type Admin struct {
	ID           int64
	Email        string
	PasswordHash string
	CreatedAt    string
	UpdatedAt    string
}
