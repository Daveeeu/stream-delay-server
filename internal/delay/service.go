package delay

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	ErrNoSegments         = errors.New("playlist has no segments")
	ErrNotEnoughBuffered  = errors.New("not enough buffered segments for requested delay")
	ErrDelayedWindowEmpty = errors.New("delayed window is empty")
	ErrPlaylistNotReady   = errors.New("delayed playlist is not ready yet")
)

type Segment struct {
	Duration float64
	FileName string
}

type Playlist struct {
	Version        int
	TargetDuration int
	MediaSequence  int
	Segments       []Segment
}

type Service struct {
	root string
}

func New(root string) *Service {
	return &Service{root: root}
}

func (s *Service) PlaylistPath(streamKey string) string {
	return filepath.Join(s.root, streamKey+".m3u8")
}

func (s *Service) SegmentPath(fileName string) string {
	return filepath.Join(s.root, filepath.Base(fileName))
}

func (s *Service) BuildDelayedPlaylist(streamKey string, delaySeconds int) (string, error) {
	playlist, err := s.loadPlaylist(streamKey)
	if err != nil {
		return "", err
	}

	filtered, err := shiftPlaylist(playlist, streamKey, delaySeconds)
	if err != nil {
		return "", err
	}
	return filtered, nil
}

func (s *Service) loadPlaylist(streamKey string) (*Playlist, error) {
	file, err := os.Open(s.PlaylistPath(streamKey))
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	playlist := &Playlist{Version: 3, TargetDuration: 2}
	var pendingDuration float64

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "#EXT-X-VERSION:"):
			playlist.Version = parseInt(strings.TrimPrefix(line, "#EXT-X-VERSION:"), playlist.Version)
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION:"):
			playlist.TargetDuration = parseInt(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:"), playlist.TargetDuration)
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			playlist.MediaSequence = parseInt(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"), playlist.MediaSequence)
		case strings.HasPrefix(line, "#EXTINF:"):
			value := strings.TrimSuffix(strings.TrimPrefix(line, "#EXTINF:"), ",")
			pendingDuration = parseFloat(value, 0)
		case line == "" || strings.HasPrefix(line, "#"):
		default:
			playlist.Segments = append(playlist.Segments, Segment{
				Duration: pendingDuration,
				FileName: filepath.Base(line),
			})
			pendingDuration = 0
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(playlist.Segments) == 0 {
		return nil, ErrNoSegments
	}
	return playlist, nil
}

func shiftPlaylist(playlist *Playlist, streamKey string, delaySeconds int) (string, error) {
	totalDuration := 0.0
	for _, segment := range playlist.Segments {
		totalDuration += segment.Duration
	}

	if totalDuration < float64(delaySeconds) {
		return "", ErrNotEnoughBuffered
	}

	cutoff := totalDuration - float64(delaySeconds)
	if cutoff <= 0 {
		return "", ErrDelayedWindowEmpty
	}

	var (
		selected      []Segment
		sequenceShift int
		accumulated   float64
	)

	for _, segment := range playlist.Segments {
		next := accumulated + segment.Duration
		if next <= cutoff {
			selected = append(selected, segment)
		} else {
			break
		}
		accumulated = next
	}

	if len(selected) == 0 {
		return "", ErrPlaylistNotReady
	}

	sequenceShift = len(playlist.Segments) - len(selected)
	mediaSequence := playlist.MediaSequence
	if sequenceShift > 0 {
		mediaSequence = playlist.MediaSequence
	}

	var builder strings.Builder
	builder.WriteString("#EXTM3U\n")
	builder.WriteString(fmt.Sprintf("#EXT-X-VERSION:%d\n", playlist.Version))
	builder.WriteString(fmt.Sprintf("#EXT-X-TARGETDURATION:%d\n", playlist.TargetDuration))
	builder.WriteString(fmt.Sprintf("#EXT-X-MEDIA-SEQUENCE:%d\n", mediaSequence))

	for _, segment := range selected {
		builder.WriteString(fmt.Sprintf("#EXTINF:%.3f,\n", segment.Duration))
		builder.WriteString(fmt.Sprintf("/delay/%s/%s\n", streamKey, segment.FileName))
	}

	return builder.String(), nil
}

func parseInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func parseFloat(value string, fallback float64) float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return fallback
	}
	return parsed
}
