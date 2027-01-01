package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

const (
	// MaxImportEntries bounds how many bookmarks can be imported in a single request.
	MaxImportEntries = 5000
	// maxImportErrors bounds how many per-row errors are included in the response.
	maxImportErrors = 100
)

// ImportFormat selects the parser used for bookmark import.
type ImportFormat string

const (
	ImportFormatAuto ImportFormat = "auto"
	ImportFormatHTML ImportFormat = "html"
	ImportFormatJSON ImportFormat = "json"
)

// DuplicateStrategy selects how an imported URL that already exists for the
// user is handled.
type DuplicateStrategy string

const (
	DuplicateSkip  DuplicateStrategy = "skip"
	DuplicateMerge DuplicateStrategy = "merge"
)

// ImportOptions configures a single bookmark import run.
type ImportOptions struct {
	Filename    string
	Format      ImportFormat
	OnDuplicate DuplicateStrategy
}

// ImportError describes a single row that failed validation or persistence.
type ImportError struct {
	Index  int
	URL    string
	Reason string
}

// ImportResult summarizes a bookmark import run.
type ImportResult struct {
	Total   int
	Created int
	Merged  int
	Skipped int
	Failed  int
	Errors  []ImportError
}

type importCandidate struct {
	rawURL            string
	tags              []string
	rate              *int
	note              *string
	customTitle       *string
	customDescription *string
	isPublic          bool
	fromHTML          bool
}

type importJSONDocument struct {
	Version   int               `json:"version"`
	Bookmarks []importJSONEntry `json:"bookmarks"`
}

type importJSONEntry struct {
	URL               string   `json:"url"`
	CustomTitle       *string  `json:"customTitle"`
	CustomDescription *string  `json:"customDescription"`
	Note              *string  `json:"note"`
	Rate              *int     `json:"rate"`
	IsPublic          bool     `json:"isPublic"`
	Tags              []string `json:"tags"`
}

// Import parses a Netscape HTML or vellichor JSON (version 1) export file and
// imports its entries for userID. Each row runs in its own transaction so a
// single invalid row or concurrent duplicate never aborts the entire batch.
// metaNotifier is called once at the end if at least one new pending page was created.
func (s *BookmarkService) Import(ctx context.Context, userID uuid.UUID, data []byte, opts ImportOptions) (ImportResult, error) {
	format := detectImportFormat(opts.Filename, opts.Format, data)
	onDup := opts.OnDuplicate
	if onDup == "" {
		onDup = DuplicateSkip
	}
	if onDup != DuplicateSkip && onDup != DuplicateMerge {
		return ImportResult{}, invalidInput("onDuplicate must be skip or merge")
	}

	candidates, err := parseImportCandidates(format, data)
	if err != nil {
		return ImportResult{}, invalidInput(err.Error())
	}
	if len(candidates) > MaxImportEntries {
		return ImportResult{}, invalidInput(fmt.Sprintf("too many bookmarks to import (max %d)", MaxImportEntries))
	}

	res := ImportResult{
		Total:  len(candidates),
		Errors: []ImportError{},
	}
	var shouldNotifyMeta bool

	for idx, c := range candidates {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		outcome, pendingMeta, rowErr := s.importOne(ctx, userID, c, onDup)
		if rowErr != nil {
			res.Failed++
			if len(res.Errors) < maxImportErrors {
				res.Errors = append(res.Errors, ImportError{
					Index:  idx,
					URL:    c.rawURL,
					Reason: rowErr.Error(),
				})
			}
			continue
		}

		switch outcome {
		case importCreated:
			res.Created++
			if pendingMeta {
				shouldNotifyMeta = true
			}
		case importMerged:
			res.Merged++
		case importSkipped:
			res.Skipped++
		}
	}

	if shouldNotifyMeta && s.metaNotifier != nil {
		s.metaNotifier()
	}

	return res, nil
}

type importOutcome int

const (
	importSkipped importOutcome = iota
	importCreated
	importMerged
)

func detectImportFormat(filename string, requested ImportFormat, data []byte) ImportFormat {
	if requested == ImportFormatHTML || requested == ImportFormatJSON {
		return requested
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".json":
		return ImportFormatJSON
	case ".html", ".htm":
		return ImportFormatHTML
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return ImportFormatJSON
	}
	return ImportFormatHTML
}

func parseImportCandidates(format ImportFormat, data []byte) ([]importCandidate, error) {
	switch format {
	case ImportFormatJSON:
		var doc importJSONDocument
		dec := json.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&doc); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return nil, errors.New("invalid JSON: unexpected trailing data")
		}
		if doc.Version != 1 {
			return nil, fmt.Errorf("unsupported JSON export version: %d (expected 1)", doc.Version)
		}
		if doc.Bookmarks == nil {
			return nil, errors.New("invalid JSON: bookmarks array is required")
		}
		out := make([]importCandidate, len(doc.Bookmarks))
		for i, b := range doc.Bookmarks {
			out[i] = importCandidate{
				rawURL:            b.URL,
				tags:              b.Tags,
				rate:              b.Rate,
				note:              b.Note,
				customTitle:       b.CustomTitle,
				customDescription: b.CustomDescription,
				isPublic:          b.IsPublic,
			}
		}
		return out, nil

	case ImportFormatHTML:
		entries, err := bookmarkhtml.Parse(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("invalid HTML bookmarks file: %w", err)
		}
		out := make([]importCandidate, len(entries))
		for i, e := range entries {
			var customTitle *string
			if title := sanitizeHTMLTitle(e.Title); title != "" && title != e.URL {
				customTitle = &title
			}
			var customDesc *string
			if desc := sanitizeHTMLDescription(e.Description); desc != "" {
				customDesc = &desc
			}
			out[i] = importCandidate{
				rawURL:            e.URL,
				tags:              e.Tags,
				customTitle:       customTitle,
				customDescription: customDesc,
				fromHTML:          true,
			}
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported import format %q", format)
	}
}

func (s *BookmarkService) importOne(ctx context.Context, userID uuid.UUID, c importCandidate, onDup DuplicateStrategy) (importOutcome, bool, error) {
	parsedURL, err := url.Parse(strings.TrimSpace(c.rawURL))
	if err != nil {
		return importSkipped, false, errors.New("url must be an absolute http or https URL")
	}
	legacyNormalized, err := normalizeBookmarkURLLegacy(*parsedURL)
	if err != nil {
		return importSkipped, false, err
	}
	normalized, err := normalizeBookmarkURL(*parsedURL)
	if err != nil {
		return importSkipped, false, err
	}
	if len(normalized.String()) > maxURLLength {
		return importSkipped, false, fmt.Errorf("url must be at most %d bytes", maxURLLength)
	}
	rate, err := normalizeRate(c.rate)
	if err != nil {
		return importSkipped, false, err
	}
	input, err := parseBookmarkInput(BookmarkInput{
		URL:               normalized,
		Tags:              c.tags,
		Rate:              c.rate,
		Note:              c.note,
		CustomTitle:       c.customTitle,
		CustomDescription: c.customDescription,
		IsPublic:          c.isPublic,
	})
	if err != nil {
		return importSkipped, false, err
	}
	input.rate = rate

	var (
		outcome      importOutcome
		pendingMeta  bool
		hitDuplicate bool
	)
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		existing, txErr := q.GetBookmarkWithPageByUserIDAndURLForUpdate(ctx, db.GetBookmarkWithPageByUserIDAndURLForUpdateParams{
			UserID: userID,
			Url:    normalized.String(),
		})
		if errors.Is(txErr, pgx.ErrNoRows) {
			if legacyStr, normStr := legacyNormalized.String(), normalized.String(); legacyStr != normStr {
				existing, txErr = q.GetBookmarkWithPageByUserIDAndURLForUpdate(ctx, db.GetBookmarkWithPageByUserIDAndURLForUpdateParams{
					UserID: userID,
					Url:    legacyStr,
				})
			}
		}
		if txErr == nil {
			if onDup == DuplicateSkip {
				outcome = importSkipped
				return nil
			}
			outcome = importMerged
			return mergeExistingBookmark(ctx, q, userID, existing, input, c.isPublic)
		}
		if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}

		page, txErr := q.GetOrCreatePage(ctx, db.GetOrCreatePageParams{
			ID:  uuid.New(),
			Url: normalized.String(),
		})
		if txErr != nil {
			return txErr
		}

		bookmark, txErr := q.CreateBookmark(ctx, db.CreateBookmarkParams{
			ID:                uuid.New(),
			UserID:            userID,
			PageID:            page.ID,
			Rate:              input.rate,
			Note:              input.note,
			CustomTitle:       input.customTitle,
			CustomDescription: input.customDescription,
			IsPublic:          c.isPublic,
		})
		if txErr != nil {
			if repository.IsUniqueViolation(txErr, repository.BookmarksUserPageKey) {
				hitDuplicate = true
				return ErrBookmarkAlreadyExists
			}
			return txErr
		}

		if _, txErr = upsertAndLinkBookmarkTags(ctx, q, bookmark.ID, input.tagNames); txErr != nil {
			return txErr
		}
		outcome = importCreated
		pendingMeta = page.MetaStatus == "pending"
		return nil
	})
	if err != nil {
		if !hitDuplicate {
			return importSkipped, false, err
		}
		// The first transaction was aborted by PostgreSQL 23505; retry skip/merge
		// in a brand-new transaction against the winning row.
		err = s.repo.WithinTx(ctx, func(q db.Querier) error {
			existing, txErr := q.GetBookmarkWithPageByUserIDAndURLForUpdate(ctx, db.GetBookmarkWithPageByUserIDAndURLForUpdateParams{
				UserID: userID,
				Url:    normalized.String(),
			})
			if txErr != nil {
				return txErr
			}
			if onDup == DuplicateSkip {
				outcome = importSkipped
				return nil
			}
			outcome = importMerged
			return mergeExistingBookmark(ctx, q, userID, existing, input, c.isPublic)
		})
		if err != nil {
			return importSkipped, false, err
		}
	}

	return outcome, pendingMeta, nil
}

func mergeExistingBookmark(
	ctx context.Context,
	q db.Querier,
	userID uuid.UUID,
	existing db.GetBookmarkWithPageByUserIDAndURLForUpdateRow,
	input parsedBookmarkInput,
	importedIsPublic bool,
) error {
	currentTags, err := q.GetTagsByBookmarkID(ctx, existing.BookmarkID)
	if err != nil {
		return err
	}
	mergedNames := make([]string, 0, len(currentTags)+len(input.tagNames))
	for _, t := range currentTags {
		mergedNames = append(mergedNames, t.Name)
	}
	mergedNames = append(mergedNames, input.tagNames...)
	// Re-deduplicate and enforce maxTagsPerBookmark on the merged union.
	normalizedTags, err := normalizeTagNames(mergedNames)
	if err != nil {
		return err
	}
	if _, err := replaceBookmarkTags(ctx, q, existing.BookmarkID, normalizedTags); err != nil {
		return err
	}

	rate := existing.Rate
	if !rate.Valid && input.rate.Valid {
		rate = input.rate
	}
	note := existing.Note
	if !note.Valid && input.note.Valid {
		note = input.note
	}
	customTitle := existing.CustomTitle
	if !customTitle.Valid && input.customTitle.Valid {
		customTitle = input.customTitle
	}
	customDescription := existing.CustomDescription
	if !customDescription.Valid && input.customDescription.Valid {
		customDescription = input.customDescription
	}
	isPublic := existing.IsPublic || importedIsPublic

	_, err = q.UpdateBookmarkRateNoteAndVisibility(ctx, db.UpdateBookmarkRateNoteAndVisibilityParams{
		ID:                existing.BookmarkID,
		UserID:            userID,
		Rate:              rate,
		Note:              note,
		CustomTitle:       customTitle,
		CustomDescription: customDescription,
		IsPublic:          isPublic,
	})
	return err
}

func sanitizeHTMLTitle(s string) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		inSpace = false
	}
	return truncateRunes(strings.TrimSpace(b.String()), maxCustomTitleLength)
}

func sanitizeHTMLDescription(s string) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return truncateRunes(strings.TrimSpace(b.String()), maxCustomDescriptionLength)
}
