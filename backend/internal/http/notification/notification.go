package notificationhttp

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	Pool   *pgxpool.Pool
	Origin string
}

func fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": code, "details": map[string]any{}}})
}

// An invalid or repeated filter must never widen a bulk update.
type filter struct {
	category string
	project  *uuid.UUID
	unread   bool
	before   *int64
}

func parseFilter(r *http.Request) (filter, bool) {
	var f filter
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return f, false
	}
	for key, values := range q {
		if len(values) != 1 {
			return f, false
		}
		value := values[0]
		switch key {
		case "category":
			switch value {
			case "collaboration", "contribution", "governance", "market", "asset", "system":
				f.category = value
			default:
				return f, false
			}
		case "projectId":
			id, err := uuid.Parse(value)
			if err != nil {
				return f, false
			}
			f.project = &id
		case "unreadOnly":
			if value != "true" && value != "false" {
				return f, false
			}
			f.unread = value == "true"
		case "before":
			n, err := strconv.ParseInt(value, 10, 64)
			if r.Method != http.MethodGet || err != nil || n <= 0 {
				return f, false
			}
			f.before = &n
		default:
			return f, false
		}
	}
	return f, true
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	f, ok := parseFilter(r)
	if !ok {
		fail(w, 400, "INVALID_FILTER")
		return
	}
	var out []byte
	err := h.Pool.QueryRow(r.Context(), `WITH mine AS (
        SELECT * FROM inbox WHERE user_id=$1
    ), in_project AS (
        SELECT * FROM mine WHERE $2::uuid IS NULL OR project_id=$2
    ), totals AS (
        SELECT category,count(*) AS unread FROM in_project
        WHERE read_at IS NULL GROUP BY category
    ), filtered AS (
        SELECT * FROM in_project WHERE ($3='' OR category=$3)
            AND (NOT $4::boolean OR read_at IS NULL)
    ), page AS (
        SELECT * FROM filtered WHERE $5::bigint IS NULL OR id<$5 ORDER BY id DESC LIMIT 20
    ), options AS (
        SELECT p.project_id,
            CASE WHEN p.owner_id=$1 THEN p.gitea_owner||'/'||p.name
                 ELSE '项目 '||p.project_id::text END AS label
        FROM projects p JOIN (SELECT DISTINCT project_id FROM mine) m USING(project_id)
    )
    SELECT jsonb_build_object(
        'userId',$1::uuid,
        'unread',(SELECT count(*) FROM mine WHERE read_at IS NULL),
        'byCategory',coalesce((SELECT jsonb_object_agg(category,unread) FROM totals),'{}'::jsonb),
        'projects',coalesce((SELECT jsonb_agg(jsonb_build_object(
            'id',project_id,'label',label) ORDER BY label,project_id) FROM options),'[]'::jsonb),
        'through',(SELECT max(id)::text FROM filtered),
        'next',(SELECT min(id)::text FROM page HAVING min(id)>(SELECT min(id) FROM filtered)),
        'items',coalesce((SELECT jsonb_agg(jsonb_build_object(
            'id',id::text,'category',category,'projectId',project_id,
            'kind',kind,'resource',resource,'summary',summary,
            'createdAt',created_at,'readAt',read_at
        ) ORDER BY id DESC) FROM page),'[]'::jsonb)
    )`, user.ID, f.project, f.category, f.unread, f.before).Scan(&out)
	if err != nil {
		log.Printf("list notifications: %v", err)
		fail(w, 500, "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

func (h Handler) Read(w http.ResponseWriter, r *http.Request) {
	if h.Origin == "" || r.Header.Get("Origin") != h.Origin {
		fail(w, 403, "ORIGIN_DENIED")
		return
	}
	user, _ := identityhttp.AuthenticatedUserFromContext(r.Context())
	f, ok := parseFilter(r)
	if !ok {
		fail(w, 400, "INVALID_FILTER")
		return
	}
	var body struct {
		ID      string `json:"id"`
		Through string `json:"through"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || (body.ID == "") == (body.Through == "") {
		fail(w, 400, "INVALID_NOTIFICATION")
		return
	}
	id := body.ID
	if body.Through != "" {
		id = body.Through
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		fail(w, 400, "INVALID_NOTIFICATION")
		return
	}
	// Both actions require a visible anchor owned by this session.
	var found bool
	err = h.Pool.QueryRow(r.Context(), `WITH scoped AS (
        SELECT id FROM inbox WHERE user_id=$1
            AND ($4::uuid IS NULL OR project_id=$4) AND ($5='' OR category=$5)
    ), anchor AS (
        SELECT id FROM scoped WHERE id=$2
    ), marked AS (
        UPDATE notifications SET read_at=now()
        WHERE user_id=$1 AND read_at IS NULL AND id IN (
            SELECT i.id FROM scoped i JOIN anchor a
                ON i.id=a.id OR ($3 AND i.id<a.id)
        )
    )
    SELECT EXISTS(SELECT FROM anchor)`, user.ID, n, body.Through != "", f.project, f.category).Scan(&found)
	if err != nil {
		log.Printf("read notifications: %v", err)
		fail(w, 500, "INTERNAL_ERROR")
		return
	}
	if !found {
		fail(w, 404, "NOTIFICATION_NOT_FOUND")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
