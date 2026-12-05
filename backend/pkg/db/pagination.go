package db

import (
	"strconv"
)

const (
	DefaultPageLimit = 50
	MaxPageLimit     = 200
)

// PageRequest defines cursor-based pagination parameters.
type PageRequest struct {
	Limit  int
	Cursor string
}

// ParsePageParams parses limit & cursor query values with safe upper bounds.
func ParsePageParams(limitStr, cursor string) PageRequest {
	limit := 0
	if limitStr != "" {
		if v, err := strconv.Atoi(limitStr); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	return PageRequest{Limit: limit, Cursor: cursor}
}

// SlicePage applies cursor/limit slicing to an already-ordered slice using an ID extractor.
func SlicePage[T any](items []T, req PageRequest, idOf func(T) string) ([]T, string) {
	if req.Cursor == "" && req.Limit <= 0 {
		return items, ""
	}
	start := 0
	if req.Cursor != "" {
		start = len(items)
		for i, item := range items {
			if idOf(item) == req.Cursor {
				start = i + 1
				break
			}
		}
	}
	if start >= len(items) {
		return []T{}, ""
	}
	rem := items[start:]
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	if len(rem) <= limit {
		return rem, ""
	}
	page := rem[:limit]
	return page, idOf(page[len(page)-1])
}
