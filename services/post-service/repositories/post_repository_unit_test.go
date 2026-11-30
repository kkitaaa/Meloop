package repositories

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type scriptedSQL struct {
	queryRows  [][]driver.Value
	searchRows [][]driver.Value
	deleteRows [][]driver.Value
	ownerRows  [][]driver.Value
	queryErr   error
	execErr    error
	rows       int64
	query      string
}

type scriptedConnector struct{ script *scriptedSQL }

func (c scriptedConnector) Connect(context.Context) (driver.Conn, error) {
	return scriptedConn{script: c.script}, nil
}
func (scriptedConnector) Driver() driver.Driver { return scriptedDriver{} }

type scriptedDriver struct{}

func (scriptedDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type scriptedConn struct{ script *scriptedSQL }

func (c scriptedConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not used")
}
func (scriptedConn) Close() error              { return nil }
func (scriptedConn) Begin() (driver.Tx, error) { return scriptedTx{}, nil }
func (scriptedConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return scriptedTx{}, nil
}
func (c scriptedConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.script.query = query
	if c.script.queryErr != nil {
		return nil, c.script.queryErr
	}
	if strings.Contains(query, "DELETE FROM publicacion") {
		if c.script.execErr != nil {
			return nil, c.script.execErr
		}
		return &scriptedRows{columns: []string{"media_url"}, values: c.script.deleteRows}, nil
	}
	columns := []string{"id", "author", "content", "music", "media", "created", "likes", "liked"}
	if strings.Contains(query, "SELECT EXISTS") {
		columns = []string{"exists"}
	}
	if strings.Contains(query, "COUNT(1)") {
		columns = []string{"count"}
	}
	values := c.script.queryRows
	if strings.Contains(query, "JOIN usuario u ON p.id_usuario = u.id_usuario") {
		columns = []string{
			"id", "author", "username", "content",
			"music_id", "song_id", "spotify_id", "title",
			"artist", "media", "created", "likes",
			"comments", "liked",
		}
		values = c.script.searchRows
	}
	if strings.Contains(query, "SELECT id_usuario FROM publicacion") {
		columns = []string{"author"}
		if c.script.ownerRows != nil {
			values = c.script.ownerRows
		}
	}
	if strings.Contains(query, "SELECT DISTINCT") {
		columns = []string{"author"}
	}
	if strings.Contains(query, "FOR UPDATE") {
		columns = []string{"author", "created"}
		values = c.script.ownerRows
	}
	return &scriptedRows{columns: columns, values: values}, nil
}
func (c scriptedConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	if c.script.execErr != nil {
		return nil, c.script.execErr
	}
	return driver.RowsAffected(c.script.rows), nil
}

type scriptedTx struct{}

func (scriptedTx) Commit() error   { return nil }
func (scriptedTx) Rollback() error { return nil }

type scriptedRows struct {
	columns []string
	values  [][]driver.Value
	index   int
}

func (r *scriptedRows) Columns() []string { return r.columns }
func (*scriptedRows) Close() error        { return nil }
func (r *scriptedRows) Next(dest []driver.Value) error {
	if r.index >= len(r.values) {
		return io.EOF
	}
	copy(dest, r.values[r.index])
	r.index++
	return nil
}

func newScriptedPostRepository(script *scriptedSQL) (*SQLPostRepository, func()) {
	db := sql.OpenDB(scriptedConnector{script: script})
	return NewPostRepository(db), func() { _ = db.Close() }
}

func postRow() []driver.Value {
	return []driver.Value{"post-1", "author-1", "hello", nil, "https://media", time.Now(), int64(2), true}
}

func TestSQLPostRepositoryReadMethods(t *testing.T) {
	ctx := context.Background()
	script := &scriptedSQL{
		queryRows: [][]driver.Value{postRow()},
		searchRows: [][]driver.Value{{
			"post-1",
			"author-1",
			"author",
			"hello",
			nil,
			nil,
			nil,
			nil,
			nil,
			"https://media",
			time.Now(),
			int64(2),
			int64(0),
			true,
		}},
	}
	repo, closeDB := newScriptedPostRepository(script)
	defer closeDB()
	if post, err := repo.GetPostByID(ctx, "post-1", "viewer"); err != nil || post.ID != "post-1" || !post.IsLiked {
		t.Fatalf("GetPostByID = %#v, %v", post, err)
	}
	if posts, err := repo.GetPostsByAuthor(ctx, "author-1", "viewer", 10, 0); err != nil || len(posts) != 1 {
		t.Fatalf("GetPostsByAuthor = %#v, %v", posts, err)
	}
	if posts, err := repo.SearchPosts(ctx, "hello", "viewer", 10, 0); err != nil || len(posts) != 1 {
		t.Fatalf("SearchPosts = %#v, %v", posts, err)
	}
	if posts, err := repo.GetSavedPosts(ctx, "viewer", nil, 10, 0); err != nil || len(posts) != 1 {
		t.Fatalf("GetSavedPosts = %#v, %v", posts, err)
	}
	script.queryRows = [][]driver.Value{{"author-1"}, {"author-2"}}
	if ids, err := repo.ListSearchPostAuthorIDs(ctx, "hello"); err != nil || len(ids) != 2 {
		t.Fatalf("ListSearchPostAuthorIDs = %v, %v", ids, err)
	}
	if ids, err := repo.ListSavedPostAuthorIDs(ctx, "viewer"); err != nil || len(ids) != 2 {
		t.Fatalf("ListSavedPostAuthorIDs = %v, %v", ids, err)
	}
	script.queryRows = [][]driver.Value{{"author-1"}}
	if id, err := repo.GetPostAuthorID(ctx, "post-1"); err != nil || id != "author-1" {
		t.Fatalf("GetPostAuthorID = %q, %v", id, err)
	}
	script.queryRows = nil
	script.searchRows = nil
	if _, err := repo.GetPostByID(ctx, "missing", "viewer"); !errors.Is(err, ErrPostNotFound) {
		t.Fatalf("missing GetPostByID error = %v", err)
	}
	if posts, err := repo.GetPostsByAuthor(ctx, "author", "viewer", 10, 0); err != nil || posts == nil || len(posts) != 0 {
		t.Fatalf("empty GetPostsByAuthor = %#v, %v", posts, err)
	}
	if posts, err := repo.SearchPosts(ctx, "missing", "viewer", 10, 0); err != nil || posts == nil || len(posts) != 0 {
		t.Fatalf("empty SearchPosts = %#v, %v", posts, err)
	}
	if ids, err := repo.ListSearchPostAuthorIDs(ctx, "missing"); err != nil || len(ids) != 0 {
		t.Fatalf("empty ListSearchPostAuthorIDs = %#v, %v", ids, err)
	}
	if posts, err := repo.GetSavedPosts(ctx, "viewer", nil, 10, 0); err != nil || posts == nil || len(posts) != 0 {
		t.Fatalf("empty GetSavedPosts = %#v, %v", posts, err)
	}
}

func TestSQLPostRepositoryMutationSuccessPaths(t *testing.T) {
	ctx := context.Background()
	script := &scriptedSQL{
		rows:       1,
		queryRows:  [][]driver.Value{{int64(0)}},
		ownerRows:  [][]driver.Value{{"author-1", time.Now()}},
		deleteRows: [][]driver.Value{{""}},
	}
	repo, closeDB := newScriptedPostRepository(script)
	defer closeDB()
	if err := repo.UpdatePost(ctx, "post-1", "author-1", "updated"); err != nil {
		t.Fatalf("UpdatePost: %v", err)
	}
	if _, err := repo.DeletePost(ctx, "post-1", "author-1"); err != nil {
		t.Fatalf("DeletePost: %v", err)
	}
	if err := repo.SavePost(ctx, "user", "post-1"); err != nil {
		t.Fatalf("SavePost: %v", err)
	}
	if err := repo.UnsavePost(ctx, "user", "post-1"); err != nil {
		t.Fatalf("UnsavePost: %v", err)
	}
	if err := repo.RemoveLike(ctx, "post-1", "user"); err != nil {
		t.Fatalf("RemoveLike: %v", err)
	}
	if err := repo.AddLike(ctx, "post-1", "user"); err != nil {
		t.Fatalf("AddLike: %v", err)
	}
}

func TestSQLPostRepositoryMutationErrorsAndNotFound(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("database unavailable")
	script := &scriptedSQL{queryErr: boom, execErr: boom}
	repo, closeDB := newScriptedPostRepository(script)
	defer closeDB()
	if err := repo.UpdatePost(ctx, "post", "user", "text"); !errors.Is(err, boom) {
		t.Fatalf("UpdatePost error = %v", err)
	}
	if _, err := repo.DeletePost(ctx, "post", "user"); !errors.Is(err, boom) {
		t.Fatalf("DeletePost error = %v", err)
	}
	if err := repo.SavePost(ctx, "user", "post"); !errors.Is(err, boom) {
		t.Fatalf("SavePost error = %v", err)
	}
	if err := repo.UnsavePost(ctx, "user", "post"); !errors.Is(err, boom) {
		t.Fatalf("UnsavePost error = %v", err)
	}
	if err := repo.RemoveLike(ctx, "post", "user"); !errors.Is(err, boom) {
		t.Fatalf("RemoveLike error = %v", err)
	}
	script.execErr = nil
	script.queryErr = nil
	script.rows = 0
	script.queryRows = [][]driver.Value{{false}}
	if err := repo.UpdatePost(ctx, "post", "user", "text"); !errors.Is(err, ErrPostNotFound) {
		t.Fatalf("missing UpdatePost error = %v", err)
	}
	script.deleteRows = nil
	script.ownerRows = [][]driver.Value{{"author-1"}}
	if _, err := repo.DeletePost(ctx, "post", "user"); !errors.Is(err, ErrPostNotOwned) {
		t.Fatalf("unauthorized DeletePost error = %v", err)
	}
	script.queryRows = [][]driver.Value{{int64(1)}}
	if err := repo.AddLike(ctx, "post", "user"); !errors.Is(err, ErrAlreadyLiked) {
		t.Fatalf("duplicate AddLike error = %v", err)
	}
	script.queryErr = boom
	if _, err := repo.GetPostByID(ctx, "post", "user"); err == nil {
		t.Fatal("expected GetPostByID scan error")
	}
	if _, err := repo.GetPostsByAuthor(ctx, "author", "viewer", 10, 0); err == nil {
		t.Fatal("expected GetPostsByAuthor query error")
	}
	if _, err := repo.SearchPosts(ctx, "query", "viewer", 10, 0); err == nil {
		t.Fatal("expected SearchPosts query error")
	}
	if _, err := repo.ListSearchPostAuthorIDs(ctx, "query"); !errors.Is(err, boom) {
		t.Fatalf("list authors error = %v", err)
	}
	if _, err := repo.ListSavedPostAuthorIDs(ctx, "viewer"); !errors.Is(err, boom) {
		t.Fatalf("list saved authors error = %v", err)
	}
	if _, err := repo.GetSavedPosts(ctx, "viewer", nil, 10, 0); err == nil {
		t.Fatal("expected GetSavedPosts query error")
	}
	if _, err := repo.GetPostAuthorID(ctx, "post"); err == nil {
		t.Fatal("expected GetPostAuthorID query error")
	}
}
