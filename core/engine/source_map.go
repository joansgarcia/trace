package engine

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"
)

const (
	MaxSourceMapSize   = 50 << 20
	sourceMapColumns   = "release, file, debug_id, content"
	undashedUUIDLength = 32
)

const (
	sourceMapVersion = 3
	base64Alphabet   = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	vlqDataBits      = 5
	vlqContinuation  = 1 << vlqDataBits
	vlqMaxShift      = 30
)

const (
	sourceField      = 1
	nameField        = 4
	maxMappingFields = 5
)

var (
	ErrSourceMapNotFound = errors.New("source map not found")
	ErrSourceMapTooLarge = fmt.Errorf("the source map holds more than %d MiB", MaxSourceMapSize>>20)
	ErrDebugIDMismatch   = errors.New("the debug id of the script differs from the one in its source map")
)

type SourceMap struct {
	Release string
	File    string
	DebugID string
	Content []byte
}

type SourceMaps struct {
	data *DB
}

type MalformedSourceMapError struct {
	Reason string
}

func (e *MalformedSourceMapError) Error() string {
	return "malformed source map: " + e.Reason
}

type sourceMapDocument struct {
	Version      int                `json:"version"`
	Sources      []*string          `json:"sources"`
	Names        []string           `json:"names"`
	Mappings     *string            `json:"mappings"`
	Sections     []sourceMapSection `json:"sections"`
	DebugID      string             `json:"debugId"`
	SnakeDebugID string             `json:"debug_id"`
}

type sourceMapSection struct {
	Offset *struct {
		Line   int `json:"line"`
		Column int `json:"column"`
	} `json:"offset"`
	Map *sourceMapDocument `json:"map"`
}

func (d *sourceMapDocument) validate() error {
	if d.Version != sourceMapVersion {
		return fmt.Errorf("version must be %d", sourceMapVersion)
	}
	if d.Sections == nil {
		return d.validateMappings()
	}
	for i, section := range d.Sections {
		if section.Offset == nil || section.Map == nil {
			return fmt.Errorf("sections[%d] needs an offset and a map", i)
		}
		if err := section.Map.validateMappings(); err != nil {
			return fmt.Errorf("sections[%d]: %w", i, err)
		}
	}
	return nil
}

func (d *sourceMapDocument) validateMappings() error {
	if d.Sources == nil || d.Mappings == nil {
		return errors.New("it needs sources and mappings, or sections")
	}
	source, name := 0, 0
	line := 0
	for generated := range strings.SplitSeq(*d.Mappings, ";") {
		line++
		for segment := range strings.SplitSeq(generated, ",") {
			if segment == "" {
				continue
			}
			fields, count, ok := decodeMapping(segment)
			if !ok {
				return fmt.Errorf("mappings has an invalid segment on generated line %d", line)
			}
			if count > sourceField {
				source += fields[sourceField]
				if source < 0 || source >= len(d.Sources) {
					return fmt.Errorf("mappings points to a missing source on generated line %d", line)
				}
			}
			if count > nameField {
				name += fields[nameField]
				if name < 0 || name >= len(d.Names) {
					return fmt.Errorf("mappings points to a missing name on generated line %d", line)
				}
			}
		}
	}
	return nil
}

func NewSourceMaps(data *DB) *SourceMaps {
	return &SourceMaps{data: data}
}

func (s *SourceMaps) Save(ctx context.Context, projectID string, m SourceMap) (SourceMap, error) {
	if len(m.Content) > MaxSourceMapSize {
		return SourceMap{}, ErrSourceMapTooLarge
	}
	embeddedDebugID, err := inspectSourceMap(m.Content)
	if err != nil {
		return SourceMap{}, err
	}
	m.File = normalizeSourceMapFile(m.File)
	m.DebugID = normalizeDebugID(cmp.Or(m.DebugID, embeddedDebugID))
	if err := validateSourceMap(m); err != nil {
		return SourceMap{}, err
	}
	if embeddedDebugID != "" && m.DebugID != normalizeDebugID(embeddedDebugID) {
		return SourceMap{}, ErrDebugIDMismatch
	}

	err = s.data.withTx(ctx, "save source map", func(tx *sql.Tx) error {
		if err := requireProject(ctx, tx, projectID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO source_maps (project_id, release, file, debug_id, uploaded_at, content)
			VALUES (?, ?, ?, ?, ?, ?)`,
			projectID, m.Release, m.File, m.DebugID, formatTime(time.Now()), m.Content); err != nil {
			return fmt.Errorf("write source map: %w", err)
		}
		return nil
	})
	if err != nil {
		return SourceMap{}, err
	}
	return m, nil
}

func (s *SourceMaps) Find(ctx context.Context, projectID, release, file string) (SourceMap, error) {
	return s.find(ctx, "project_id = ? AND release = ? AND release != '' AND file = ? ORDER BY uploaded_at DESC LIMIT 1", projectID, release, normalizeSourceMapFile(file))
}

func (s *SourceMaps) FindByDebugID(ctx context.Context, projectID, debugID string) (SourceMap, error) {
	return s.find(ctx, "project_id = ? AND debug_id = ? AND debug_id != ''", projectID, normalizeDebugID(debugID))
}

func (s *SourceMaps) find(ctx context.Context, clauses string, args ...any) (SourceMap, error) {
	var m SourceMap
	err := s.data.Read.QueryRowContext(ctx, "SELECT "+sourceMapColumns+" FROM source_maps WHERE "+clauses, args...).
		Scan(&m.Release, &m.File, &m.DebugID, &m.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceMap{}, ErrSourceMapNotFound
	}
	if err != nil {
		return SourceMap{}, fmt.Errorf("find source map: %w", err)
	}
	return m, nil
}

func validateSourceMap(m SourceMap) error {
	var fields []FieldError
	if m.Release == "" && m.DebugID == "" {
		fields = append(fields, FieldError{Field: "release", Code: CodeRequired})
	}
	if m.File == "/" {
		fields = append(fields, FieldError{Field: "file", Code: CodeRequired})
	}
	if m.DebugID != "" && !uuidPattern.MatchString(m.DebugID) {
		fields = append(fields, FieldError{Field: "debug_id", Code: CodeInvalid})
	}
	if fields != nil {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func normalizeSourceMapFile(file string) string {
	file = extractPath(file)
	if unescaped, err := url.PathUnescape(file); err == nil {
		file = unescaped
	}
	return path.Clean("/" + file)
}

func normalizeDebugID(id string) string {
	id = strings.ToLower(id)
	if len(id) != undashedUUIDLength {
		return id
	}
	return strings.Join([]string{id[:8], id[8:12], id[12:16], id[16:20], id[20:]}, "-")
}

func inspectSourceMap(content []byte) (debugID string, err error) {
	var document sourceMapDocument
	if err := json.Unmarshal(content, &document); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return "", &MalformedSourceMapError{Reason: "it is not valid JSON: " + err.Error()}
		}
		return "", &MalformedSourceMapError{Reason: err.Error()}
	}
	if err := document.validate(); err != nil {
		return "", &MalformedSourceMapError{Reason: err.Error()}
	}
	return cmp.Or(document.DebugID, document.SnakeDebugID), nil
}

func decodeMapping(segment string) (fields [maxMappingFields]int, count int, ok bool) {
	value, shift := 0, 0
	for i := range len(segment) {
		digit := strings.IndexByte(base64Alphabet, segment[i])
		if digit < 0 || count == maxMappingFields || shift > vlqMaxShift {
			return fields, count, false
		}
		value |= (digit &^ vlqContinuation) << shift
		if digit&vlqContinuation != 0 {
			shift += vlqDataBits
			continue
		}
		fields[count] = decodeSign(value)
		count++
		value, shift = 0, 0
	}
	return fields, count, shift == 0 && (count == 1 || count == 4 || count == 5)
}

func decodeSign(value int) int {
	if value&1 != 0 {
		return -(value >> 1)
	}
	return value >> 1
}
