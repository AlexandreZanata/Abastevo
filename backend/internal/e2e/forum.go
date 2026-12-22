package e2e

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

// Feed is one open conversation stream.
type Feed struct {
	t      T
	name   string
	body   io.Closer
	events chan feedEvent
}

type feedEvent struct {
	kind string
	data []byte
}

// OpenFeed opens the live stream of a conversation as an anonymous reader and
// waits until the server says that it is ready. The stream outlives the journey
// that opened it, until Close.
func OpenFeed(t T, target *Target, post string) *Feed {
	t.Helper()
	c := NewClient(t, target)
	request := c.Request(http.MethodGet, "/v1/forum/posts/"+post+"/stream", nil)
	response, err := (&http.Client{}).Do(request.WithContext(context.WithoutCancel(t.Context())))
	if err != nil {
		t.Fatalf("open the stream: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("the stream answered %d %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	f := &Feed{t: t, name: request.URL.Path, body: response.Body, events: make(chan feedEvent, 32)}
	go f.read(response.Body)
	f.Wait("ready").Is("post_id", post)
	return f
}

// Close leaves the conversation.
func (f *Feed) Close() { _ = f.body.Close() }

// read runs beside the journeys, so it leaves f.t, which farewell changes, alone.
func (f *Feed) read(body io.Reader) {
	defer close(f.events)
	kind := ""
	for lines := bufio.NewScanner(body); lines.Scan(); {
		if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			kind = name
		} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
			f.events <- feedEvent{kind, []byte(data)}
		}
	}
}

// Wait returns the next event, which must be of this kind.
func (f *Feed) Wait(kind string) Answer {
	f.t.Helper()
	select {
	case event, open := <-f.events:
		if !open {
			f.t.Fatalf("%s ended before %q", f.name, kind)
		}
		if event.kind != kind {
			f.t.Fatalf("%s sent %q, want %q: %s", f.name, event.kind, kind, event.data)
		}
		return Answer{t: f.t, name: f.name + " " + kind, Raw: event.data}
	case <-time.After(10 * time.Second):
		f.t.Fatalf("%s sent no %q", f.name, kind)
	}
	return Answer{}
}

// ended reports whether the server closed the stream.
func (f *Feed) ended() bool {
	select {
	case _, open := <-f.events:
		return !open
	case <-time.After(10 * time.Second):
		return false
	}
}

// farewell checks that a stopping server sends its readers to the next one
// instead of cutting them off.
func (f *Feed) farewell(t T) {
	t.Helper()
	f.t = t
	defer f.Close()
	f.Wait("reconnect")
	if !f.ended() {
		t.Errorf("the stopping server kept the stream open")
	}
}

// forum is a conversation: a topic, its moderation, a comment that a connected
// reader sees at once, a reply, a reaction, an edit and a removal.
func forum(t T, target *Target) {
	author, reader, moderator := NewMember(t, target), NewMember(t, target), NewAdmin(t, target)
	public := NewClient(t, target)
	review := func(kind, id string, revision int) Answer {
		t.Helper()
		return moderator.change("/v1/admin/forum/"+kind+"/"+id+"/publish", Body{"expected_revision": revision})
	}

	draft := Body{"operation_id": NewID(t), "category": "FUELS", "title": "Preço da gasolina em Cuiabá", "body_text": "Onde está mais barato nesta semana?"}
	topic := author.Signed("/v1/forum/topics", draft).Want(http.StatusCreated).Is("publication_state", "PENDING_REVIEW", "revision", 1, "replayed", false)
	post := topic.Text("id")
	author.Signed("/v1/forum/topics", draft).Want(http.StatusOK).Is("id", post, "replayed", true)
	path := "/v1/forum/posts/" + post
	public.Get(path).Refused(http.StatusNotFound, "forum.not-found")
	public.Get(path+"/stream").Refused(http.StatusNotFound, "forum.not-found")
	review("posts", post, 1).Want(http.StatusOK).Is("PublicationState", "PUBLISHED")
	public.Get(path).Want(http.StatusOK).Is("post.id", post, "post.title", draft["title"], "post.body_text", draft["body_text"], "post.like_count", 0)
	public.Get("/v1/forum/posts").Want(http.StatusOK).Is("items.0.id", post, "items.0.category", "FUELS")

	feed := OpenFeed(t, target, post)
	defer feed.Close()
	words := Body{"operation_id": NewID(t), "body_text": "Na avenida central estava 5,79."}
	made := reader.Signed(path+"/comments", words).Want(http.StatusOK).Is("post_id", post, "publication_state", "PENDING_REVIEW", "replayed", false)
	comment := made.Text("id")
	reader.Signed(path+"/comments", words).Want(http.StatusOK).Is("id", comment, "replayed", true)
	reader.Signed(path+"/comments", words.With(Body{"body_text": "Outro texto."})).Refused(http.StatusConflict, "forum.conflict")
	reader.Post(path+"/comments", reader.Session().With(words)).Refused(http.StatusUnauthorized, "forum.auth-required")
	public.Get(path+"/comments").Want(http.StatusOK).Is("items", []any{})

	// The first event is the approved comment: the pending one said nothing.
	review("comments", comment, 1).Want(http.StatusOK)
	feed.Wait("comment").Is("comment.id", comment, "comment.body_text", words["body_text"], "comment.like_count", 0)
	reply := author.Signed(path+"/comments", Body{"operation_id": NewID(t), "parent_id": comment, "body_text": "Obrigado pela dica."}).Want(http.StatusOK).Is("parent_id", comment, "depth", 1).Text("id")
	review("comments", reply, 1).Want(http.StatusOK)
	feed.Wait("comment").Is("comment.id", reply, "comment.parent_id", comment)
	public.Get("/v1/forum/comments/"+comment+"/replies").Want(http.StatusOK).Is("items.0.id", reply)

	like := Body{"operation_id": NewID(t), "reaction": "LIKE"}
	author.Signed("/v1/forum/comments/"+comment+"/reaction", like).Want(http.StatusOK).Is("reaction", "LIKE", "like_count", 1, "replayed", false)
	feed.Wait("comment_reactions").Is("comment_id", comment, "like_count", 1, "dislike_count", 0)
	author.Signed("/v1/forum/comments/"+comment+"/reaction", like).Want(http.StatusOK).Is("like_count", 1, "replayed", true)
	reader.Signed(path+"/reaction", Body{"operation_id": NewID(t), "reaction": "DISLIKE"}).Want(http.StatusOK).Is("dislike_count", 1)
	feed.Wait("post_reactions").Is("like_count", 0, "dislike_count", 1)
	author.Signed("/v1/forum/owner/reactions", Body{"post_id": post}).Want(http.StatusOK).Is("post_reaction", "NONE", "comments.0.comment_id", comment, "comments.0.reaction", "LIKE")

	// Another account cannot change the comment; the answer is that of a
	// comment that does not exist.
	edit := Body{"operation_id": NewID(t), "expected_revision": 2, "body_text": "Texto trocado."}
	author.Signed("/v1/forum/comments/"+comment+"/edit", edit).Refused(http.StatusNotFound, "forum.not-found")
	author.Signed("/v1/forum/comments/"+comment+"/remove", Body{"operation_id": NewID(t), "expected_revision": 2}).Refused(http.StatusNotFound, "forum.not-found")
	public.Get(path+"/comments").Want(http.StatusOK).Is("items.0.id", comment, "items.0.revision", 2, "items.0.body_text", words["body_text"], "items.0.reply_count", 1, "items.0.like_count", 1)

	// An edited comment leaves the public page until it is approved again.
	reader.Signed("/v1/forum/comments/"+comment+"/edit", edit).Want(http.StatusOK).Is("revision", 3, "publication_state", "PENDING_REVIEW")
	feed.Wait("comment_gone").Is("comment_id", comment)
	public.Get(path+"/comments").Want(http.StatusOK).Is("items", []any{})
	review("comments", comment, 2).Want(http.StatusConflict) // what the moderator read is gone
	review("comments", comment, 3).Want(http.StatusOK)
	feed.Wait("comment").Is("comment.id", comment, "comment.body_text", "Texto trocado.", "comment.revision", 4)
	reader.Signed("/v1/forum/comments/"+comment+"/remove", Body{"operation_id": NewID(t), "expected_revision": 4}).Want(http.StatusOK).Is("publication_state", "REMOVED")
	feed.Wait("comment_gone").Is("comment_id", comment)
	public.Get(path+"/comments").Want(http.StatusOK).Is("items", []any{})
	target.AfterStop = append(target.AfterStop, OpenFeed(t, target, post).farewell)
}
