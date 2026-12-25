package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lizhian/oce-go/internal/store"
)

func validateWorkspace(label *store.WorkspaceLabel) error {
	for _, field := range []struct {
		name  string
		value *string
		max   int
	}{
		{"project", &label.Project, 256}, {"branch", &label.Branch, 512}, {"worktree", &label.Worktree, 4096},
	} {
		*field.value = strings.TrimSpace(*field.value)
		if utf8.RuneCountInString(*field.value) > field.max || strings.IndexFunc(*field.value, unicode.IsControl) >= 0 {
			return validation("value_error", "Invalid workspace label", "body", "workspace", field.name)
		}
	}
	return nil
}

func workspaceError(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return &responseError{404, "工作区不存在"}
	case errors.Is(err, store.ErrWorkspaceChanged):
		return &responseError{409, err.Error()}
	default:
		return err
	}
}

func (s server) workspaces(r *http.Request) (any, error) {
	list, err := s.e.DB.Workspaces(r.Context(), s.e.ActiveID())
	return object{"workspaces": list}, err
}

func (s server) labelWorkspace(r *http.Request) (any, error) {
	var in struct {
		Version   int                   `json:"version"`
		Workspace *store.WorkspaceLabel `json:"workspace"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Workspace == nil || in.Version < 1 {
		return nil, &responseError{422, "需要当前版本和工作区信息"}
	}
	if err := validateWorkspace(in.Workspace); err != nil {
		return nil, err
	}
	err := s.e.DB.LabelWorkspace(r.Context(), r.PathValue("chain"), in.Version, *in.Workspace)
	return in.Workspace, workspaceError(err)
}

func (s server) workspaceFiles(r *http.Request) (any, error) {
	q := r.URL.Query()
	filter, search := q.Get("status"), strings.TrimSpace(q.Get("q"))
	switch filter {
	case "", "ready", "pending", "error", "missing", "skipped", "path_pending":
	default:
		return nil, &responseError{422, "无效的文件状态"}
	}
	page := 1
	if q.Has("page") {
		n, err := strconv.Atoi(q.Get("page"))
		if err != nil || n < 1 || n > 10000000 {
			return nil, &responseError{422, "无效的页码"}
		}
		page = n
	}
	if utf8.RuneCountInString(search) > 4096 {
		return nil, &responseError{422, "搜索内容过长"}
	}
	const limit = 50
	files, total, err := s.e.DB.WorkspaceFiles(r.Context(), s.e.ActiveID(), r.PathValue("chain"), filter, search, (page-1)*limit, limit)
	return object{"files": files, "total": total, "page": page, "page_size": limit}, workspaceError(err)
}
