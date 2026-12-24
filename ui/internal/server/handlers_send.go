package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/internal/outbox"
)

// Sending files to a machine, in two steps. What is shared (from another app through the
// system's share sheet, or picked on the send page) is first kept in the panel's outbox; then
// the user picks the machine, and only that second step, a normal protected action, moves
// anything across the mesh.

const (
	uploadTime  = 15 * time.Minute
	maxTextPart = 64 << 10
	keyField    = "key" // the session's key, put into the send page's form by its script
)

type sendFile struct {
	Name string
	Size string
}

type sendView struct {
	Page
	ID       string
	Files    []sendFile
	Total    string
	Machines []machineChip
	Done     string // the machine the last batch went to
	DoneN    int
	Folder   string
	Missing  bool // the address named a batch that is not there any more
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func (s *Server) sendPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "send")
	v := sendView{Page: p, Machines: s.machineChips(s.fleet.View(r.Context()), "")}
	q := r.URL.Query()
	if id := q.Get("id"); id != "" {
		if batch, err := s.outbox.Get(id); err == nil {
			v.ID, v.Total = batch.ID, humanSize(batch.Bytes)
			for _, f := range batch.Files {
				v.Files = append(v.Files, sendFile{Name: f.Name, Size: humanSize(f.Size)})
			}
		} else {
			v.Missing = true
		}
	}
	if host := q.Get("done"); mesh.ValidName(host) {
		v.Done = host
		v.DoneN, _ = strconv.Atoi(q.Get("n"))
		if folder := q.Get("in"); folderOK(folder) {
			v.Folder = folder
		}
	}
	s.renderPage(w, http.StatusOK, "send", "base", v)
}

func folderOK(s string) bool {
	if s == "" || len(s) > 200 || s[0] != '/' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/@+-", r)) {
			return false
		}
	}
	return true
}

// share takes what another app shared (the installed panel is a share target) or what the send
// page's own form uploads, and keeps it in the outbox. Nothing leaves the device here.
//
// Who may post: a signed-in browser, and only as its own navigation. The share sheet starts
// one that belongs to no site ("none"); the send page's form is the panel's own and carries the
// session's key. What arrives without the key is only kept, never sent: sending is an action. A form on any other site is refused twice over: the browser does not send
// the session cookie with it, and it would say where it came from.
func (s *Server) share(w http.ResponseWriter, r *http.Request) {
	site := fetchSite(r)
	if site != "none" && site != "same-origin" && site != "" {
		s.refused(r, "share from elsewhere")
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// A form posted from a page whose policy is "no referrer" (every page of the panel) says
	// "Origin: null" even to its own server. The browser's own word that the form is the
	// panel's (same-origin) is what counts then; a client that sends no such word must name
	// the panel as its origin.
	origin := r.Header.Get("Origin")
	if site == "same-origin" && origin != "null" && origin != "http://"+r.Host ||
		site == "" && origin != "http://"+r.Host {
		s.refused(r, "share from elsewhere")
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := s.sessionOf(r)
	if id == "" {
		http.Redirect(w, r, "/signin", http.StatusSeeOther)
		return
	}
	needToken := site != "none"

	// Files take longer than a page: this request alone gets more time.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(s.now().Add(uploadTime))
	_ = rc.SetWriteDeadline(s.now().Add(uploadTime))
	r.Body = http.MaxBytesReader(w, r.Body, outbox.MaxBytes+(1<<20))
	parts, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	batch, err := s.outbox.New()
	if err != nil {
		s.log.Printf("share: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer batch.Abort()

	var text []string
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		name := part.FormName()
		switch {
		case part.FileName() == "" && name == keyField:
			token, _ := io.ReadAll(io.LimitReader(part, 256))
			if s.sessions.CSRFValid(id, string(token)) {
				needToken = false
			}
		case part.FileName() == "" && (name == "title" || name == "text" || name == "url"):
			value, _ := io.ReadAll(io.LimitReader(part, maxTextPart))
			if v := strings.TrimSpace(string(value)); v != "" {
				text = append(text, v)
			}
		case part.FileName() != "":
			if needToken {
				s.refused(r, "share without the session's key")
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if err := batch.Add(part.FileName(), part); err != nil {
				s.shareFailed(w, r, err)
				return
			}
		}
	}
	if needToken {
		s.refused(r, "share without the session's key")
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if len(text) > 0 {
		// A link or a note shared as text travels as a small text file.
		name := "shared-" + s.now().Format("20060102-150405") + ".txt"
		if err := batch.Add(name, strings.NewReader(strings.Join(text, "\n")+"\n")); err != nil {
			s.shareFailed(w, r, err)
			return
		}
	}
	done, err := batch.Commit()
	if err != nil {
		http.Redirect(w, r, "/send", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/send?id="+done.ID, http.StatusSeeOther)
}

func (s *Server) shareFailed(w http.ResponseWriter, r *http.Request, err error) {
	p := s.newPage(r, "send")
	msg := p.T("error.internal")
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, outbox.ErrTooBig), errors.As(err, &tooBig):
		msg = p.T("send.too_big")
	case errors.Is(err, outbox.ErrTooMany):
		msg = p.T("send.too_many", outbox.MaxFiles)
	default:
		s.log.Printf("share: %v", err)
	}
	http.Error(w, msg, http.StatusRequestEntityTooLarge)
}

// apiSend copies a batch of the outbox into a machine's inbox.
func (s *Server) apiSend(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		ID   string `json:"id"`
		Host string `json:"host"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	if !mesh.ValidName(in.Host) || !outbox.ValidID(in.ID) {
		return result{}, refuse("error.invalid")
	}
	res := result{Target: in.Host}
	if m, ok := s.fleet.View(r.Context()).Member(in.Host); !ok || m.Kind != mesh.KindMachine {
		return res, refuse("error.no_device", in.Host)
	}
	batch, err := s.outbox.Get(in.ID)
	if err != nil {
		return res, refuse("send.gone")
	}
	paths := make([]string, 0, len(batch.Files))
	for _, f := range batch.Files {
		paths = append(paths, f.Path)
	}
	res.Target = fmt.Sprintf("%s (%d files, %s)", in.Host, len(paths), humanSize(batch.Bytes))
	// Files take longer than other actions.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(s.now().Add(uploadTime + time.Minute))
	folder, err := s.backend.SendFiles(r.Context(), in.Host, paths)
	if err != nil {
		return res, err
	}
	s.outbox.Remove(in.ID)
	q := url.Values{"done": {in.Host}, "n": {strconv.Itoa(len(paths))}, "in": {folder}}
	res.Message = p.T("send.done", len(paths), in.Host)
	res.Data = map[string]string{"redirect": "/send?" + q.Encode()}
	return res, nil
}

// apiSendDrop forgets a batch that will not be sent.
func (s *Server) apiSendDrop(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	if !outbox.ValidID(in.ID) {
		return result{}, refuse("error.invalid")
	}
	s.outbox.Remove(in.ID)
	return result{Message: p.T("send.dropped"), Data: map[string]string{"redirect": "/send"}}, nil
}
