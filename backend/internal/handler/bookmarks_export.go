package handler

import (
	"context"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

const (
	exportHTMLFileName = "vellichor-bookmarks.html"
	exportJSONFileName = "vellichor-bookmarks.json"
	exportCSVFileName  = "vellichor-bookmarks.csv"
)

// ExportBookmarks returns every bookmark of the authenticated user as HTML (default), JSON, or CSV.
func (h *Handler) ExportBookmarks(ctx context.Context, params api.ExportBookmarksParams) (api.ExportBookmarksRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	format := params.Format.Or(api.ExportBookmarksFormatHTML)
	switch format {
	case api.ExportBookmarksFormatHTML:
		rc, err := h.bookmarks.ExportStream(ctx, userID, service.ExportFormatHTML)
		if err != nil {
			return nil, err
		}
		return &api.ExportBookmarksOKTextHTMLHeaders{
			ContentDisposition: api.NewOptString(`attachment; filename="` + exportHTMLFileName + `"`),
			Response:           api.ExportBookmarksOKTextHTML{Data: rc},
		}, nil

	case api.ExportBookmarksFormatCsv:
		rc, err := h.bookmarks.ExportStream(ctx, userID, service.ExportFormatCSV)
		if err != nil {
			return nil, err
		}
		return &api.ExportBookmarksOKTextCsvHeaders{
			ContentDisposition: api.NewOptString(`attachment; filename="` + exportCSVFileName + `"`),
			Response:           api.ExportBookmarksOKTextCsv{Data: rc},
		}, nil

	case api.ExportBookmarksFormatJSON:
		doc, err := h.bookmarks.ExportJSON(ctx, userID)
		if err != nil {
			return nil, err
		}
		entries := make([]api.BookmarkExportEntry, len(doc.Bookmarks))
		for i, b := range doc.Bookmarks {
			tags := b.Tags
			if tags == nil {
				tags = []string{}
			}
			entries[i] = api.BookmarkExportEntry{
				URL:               b.URL,
				Title:             optNilString(b.Title),
				Description:       optNilString(b.Description),
				CustomTitle:       optNilString(b.CustomTitle),
				CustomDescription: optNilString(b.CustomDescription),
				Note:              optNilString(b.Note),
				Rate:              optNilInt(b.Rate),
				IsPublic:          b.IsPublic,
				Tags:              tags,
				CreatedAt:         b.CreatedAt,
				UpdatedAt:         b.UpdatedAt,
			}
		}
		return &api.BookmarkExportHeaders{
			ContentDisposition: api.NewOptString(`attachment; filename="` + exportJSONFileName + `"`),
			Response: api.BookmarkExport{
				Version:    api.BookmarkExportVersion1,
				ExportedAt: doc.ExportedAt,
				Bookmarks:  entries,
			},
		}, nil

	default:
		return apiError[api.ExportBookmarksBadRequest](ctx, errCodeInvalidRequest, "format must be html, json, or csv"), nil
	}
}

func optNilString(v *string) api.OptNilString {
	if v == nil {
		return api.OptNilString{Null: true, Set: true}
	}
	return api.NewOptNilString(*v)
}

func optNilInt(v *int) api.OptNilInt {
	if v == nil {
		return api.OptNilInt{Null: true, Set: true}
	}
	return api.NewOptNilInt(*v)
}
