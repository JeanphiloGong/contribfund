package notificationhttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	identityhttp "github.com/JeanphiloGong/contribfund/internal/http/identity"
	"github.com/JeanphiloGong/contribfund/internal/identity"
	"github.com/JeanphiloGong/contribfund/internal/notification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInbox(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("NOTIFICATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("use a disposable notification test database")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	alice, bob := uuid.NewString(), uuid.NewString()
	sessions := map[string]string{}
	for _, id := range []string{alice, bob} {
		session, err := identity.NewSession(id, time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
        VALUES($1,hashtextextended($1::uuid::text,0),'lab',now(),now())`, id); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(ctx, "DELETE FROM users WHERE user_id=$1", id)
		defer db.Exec(ctx, "DELETE FROM notifications WHERE user_id=$1", id)
		if _, err = db.Exec(ctx, `INSERT INTO sessions(session_id_hash,user_id,expires_at,last_seen_at,created_at)
        VALUES($1,$2,$3,now(),now())`, session.Hash, id, session.ExpiresAt); err != nil {
			t.Fatal(err)
		}
		defer db.Exec(ctx, "DELETE FROM sessions WHERE user_id=$1", id)
		sessions[id] = session.Token
	}
	send := func(user string, m notification.Message) {
		t.Helper()
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err = notification.Insert(ctx, tx, user, m); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "https://lab.test"
	h := Handler{db, origin}
	required := identityhttp.RequireAuthenticatedSession(identity.NewStore(db), time.Now)
	call := func(id, query, body, site string, want int) []byte {
		t.Helper()
		path, method, action := "/api/v1/me/notifications", "GET", h.List
		if body != "" {
			method = "POST"
			path += "/read"
			action = h.Read
		}
		req := httptest.NewRequest(method, path+query, strings.NewReader(body))
		if id != "" {
			req.AddCookie(&http.Cookie{Name: "contribfund_session", Value: sessions[id]})
		}
		req.Header.Set("Origin", site)
		rec := httptest.NewRecorder()
		required(http.HandlerFunc(action)).ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	type page struct {
		ByCategory    map[string]int
		Projects      []struct{ ID, Label string }
		Unread        int
		Through, Next string
		Items         []struct{ ID string }
	}
	list := func(id, query string, want int) page {
		t.Helper()
		var p page
		if err := json.Unmarshal(call(id, query, "", "", 200), &p); err != nil || p.Unread != want {
			t.Fatalf("unread=%d want=%d err=%v", p.Unread, want, err)
		}
		return p
	}
	call("", "", "", "", 401)
	call(alice, "?before=bad", "", "", 400)
	list(alice, "", 0)
	wallet := func(key string) notification.Message {
		return notification.Message{EventKey: key, Category: "system", Kind: "wallet_review", Resource: "settings", Summary: "核对钱包"}
	}
	for i := range 21 {
		send(alice, wallet(fmt.Sprint(i)))
	}
	send(bob, wallet("1"))
	p := list(alice, "", 21)
	if len(p.Items) != 20 || p.Next == "" || len(list(alice, "?before="+p.Next, 21).Items) != 1 {
		t.Fatal("pagination")
	}
	one := fmt.Sprintf(`{"id":"%s"}`, p.Items[0].ID)
	all := fmt.Sprintf(`{"through":"%s"}`, p.Through)
	call(bob, "", one, origin, 404)
	call(bob, "", all, origin, 404)
	call(alice, "", all, "https://other.test", 403)
	call(alice, "", `{"id":"1","through":"1"}`, origin, 400)
	list(alice, "", 21)
	call(alice, "", one, origin, 204)
	call(alice, "", one, origin, 204)
	list(alice, "", 20)
	send(alice, wallet("new"))
	call(alice, "", all, origin, 204)
	call(alice, "", all, origin, 204)
	list(alice, "", 1)
	list(bob, "", 1)

	// Two projects and two kinds of project mail plus a system notice.
	x, y := uuid.NewString(), uuid.NewString()
	for _, id := range []string{x, y} {
		if _, err = db.Exec(ctx, `INSERT INTO projects
            (project_id,owner_id,gitea_owner,name,description,idempotency_key,request_hash)
            VALUES($1,$2,'lab',$1::uuid::text,'',$1::uuid::text,'test')`, id, alice); err != nil {
			t.Fatal(err)
		}
	}
	defer db.Exec(ctx, "DELETE FROM projects WHERE project_id IN ($1,$2)", x, y)
	defer db.Exec(ctx, "DELETE FROM notifications WHERE user_id IN ($1,$2)", alice, bob)
	proposal := func(project *string, key string) notification.Message {
		return notification.Message{EventKey: key, Category: "governance", Kind: "proposal_created",
			ProjectID: project, Resource: key, Summary: "新提案"}
	}
	send(alice, proposal(&x, "x:1"))
	send(alice, proposal(&y, "y:1"))
	send(alice, notification.Message{EventKey: "x:pr", Category: "collaboration", Kind: "pr_review", ProjectID: &x, Resource: "17", Summary: "待审核"})
	q := "?category=governance&unreadOnly=true&projectId=" + x
	p = list(alice, q, 4)
	if len(p.Items) != 1 || len(p.Projects) != 2 || p.ByCategory["governance"] != 1 ||
		p.ByCategory["collaboration"] != 1 || p.ByCategory["system"] != 0 {
		t.Fatalf("bad scope %+v", p)
	}
	if len(list(bob, "?projectId="+x, 1).Projects) != 0 {
		t.Fatal("project leak")
	}
	scoped := fmt.Sprintf(`{"through":"%s"}`, p.Through)
	call(alice, "?category=governance&projectId="+y, scoped, origin, 404)
	for _, bad := range []string{"?category=bad", "?projectId=bad", "?unreadOnly=1", "?category=system&category=asset", "?projectID=" + x} {
		call(alice, bad, scoped, origin, 400)
	}
	send(alice, proposal(&x, "x:2"))
	call(alice, q, scoped, origin, 204)
	call(alice, q, scoped, origin, 204)
	if got := list(alice, q, 4); len(got.Items) != 1 || got.Through == p.Through {
		t.Fatal("wrong cutoff")
	}
	if len(list(alice, "?category=governance&projectId="+x, 4).Items) != 2 {
		t.Fatal("read items missing")
	}
	allCounts := list(alice, "", 4).ByCategory
	if allCounts["system"] != 1 || allCounts["governance"] != 2 || allCounts["collaboration"] != 1 {
		t.Fatal(allCounts)
	}

	// Bob may be notified about a project without having access to its path.
	send(bob, proposal(&x, "x:2"))
	if got := list(bob, "?projectId="+x, 2); len(got.Projects) != 1 || got.Projects[0].Label != "项目 "+x {
		t.Fatalf("unexpected label for non-owner: %+v", got.Projects)
	}
}
