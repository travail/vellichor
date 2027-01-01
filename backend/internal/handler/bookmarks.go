package handler

import (
	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

func bookmarkInputToService(req *api.BookmarkInput) service.BookmarkInput {
	in := service.BookmarkInput{
		URL:      req.URL,
		Tags:     req.Tags,
		IsPublic: req.IsPublic.Or(false),
	}
	if req.Rate.IsSet() && !req.Rate.IsNull() {
		v := req.Rate.Value
		in.Rate = &v
	}
	if req.Note.IsSet() && !req.Note.IsNull() {
		v := req.Note.Value
		in.Note = &v
	}
	if req.CustomTitle.IsSet() && !req.CustomTitle.IsNull() {
		v := req.CustomTitle.Value
		in.CustomTitle = &v
	}
	if req.CustomDescription.IsSet() && !req.CustomDescription.IsNull() {
		v := req.CustomDescription.Value
		in.CustomDescription = &v
	}
	return in
}

func bookmarkToAPI(b service.Bookmark) api.Bookmark {
	tags := make([]api.Tag, 0, len(b.Tags))
	for _, t := range b.Tags {
		tags = append(tags, tagToAPI(t))
	}
	res := api.Bookmark{
		ID:        b.ID,
		Page:      pageToAPI(b.Page),
		Tags:      tags,
		IsPublic:  b.IsPublic,
		IsPinned:  api.NewOptBool(b.IsPinned),
		CreatedAt: b.CreatedAt,
		UpdatedAt: b.UpdatedAt,
	}
	if b.ReadAt != nil {
		res.ReadAt = api.NewOptNilDateTime(*b.ReadAt)
	} else {
		res.ReadAt.SetToNull()
	}
	if b.ArchivedAt != nil {
		res.ArchivedAt = api.NewOptNilDateTime(*b.ArchivedAt)
	} else {
		res.ArchivedAt.SetToNull()
	}
	if b.Rate != nil {
		res.Rate = api.NewOptNilInt(*b.Rate)
	} else {
		res.Rate.SetToNull()
	}
	if b.Note != nil {
		res.Note = api.NewOptNilString(*b.Note)
	} else {
		res.Note.SetToNull()
	}
	if b.CustomTitle != nil {
		res.CustomTitle = api.NewOptNilString(*b.CustomTitle)
	} else {
		res.CustomTitle.SetToNull()
	}
	if b.CustomDescription != nil {
		res.CustomDescription = api.NewOptNilString(*b.CustomDescription)
	} else {
		res.CustomDescription.SetToNull()
	}
	return res
}

func bookmarkListToAPI(list service.BookmarkList) *api.BookmarkList {
	items := make([]api.Bookmark, 0, len(list.Items))
	for _, b := range list.Items {
		items = append(items, bookmarkToAPI(b))
	}
	return &api.BookmarkList{Items: items, Total: list.Total}
}

func pageToAPI(p service.Page) api.Page {
	res := api.Page{ID: p.ID, URL: p.URL}
	if p.Title != nil {
		res.Title = api.NewOptNilString(*p.Title)
	} else {
		res.Title.SetToNull()
	}
	if p.Description != nil {
		res.Description = api.NewOptNilString(*p.Description)
	} else {
		res.Description.SetToNull()
	}
	if p.FaviconURL != nil {
		res.FaviconUrl = api.NewOptNilURI(*p.FaviconURL)
	} else {
		res.FaviconUrl.SetToNull()
	}
	if p.MetaStatus != "" {
		res.MetaStatus = api.NewOptPageMetaStatus(api.PageMetaStatus(p.MetaStatus))
	}
	return res
}

func tagToAPI(t service.Tag) api.Tag {
	return api.Tag{
		ID:        t.ID,
		Name:      t.Name,
		CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt,
	}
}

func tagsToAPI(tags []service.Tag) []api.Tag {
	items := make([]api.Tag, 0, len(tags))
	for _, t := range tags {
		items = append(items, tagToAPI(t))
	}
	return items
}

func userToAPI(u service.User) *api.User {
	return &api.User{
		ID:        u.ID,
		Name:      u.Name,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}
