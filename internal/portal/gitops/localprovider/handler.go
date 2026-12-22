package localprovider

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jkratz55/nanaki/internal/portal/gitops"
)

// Handler does what people would do on the web pages of a Git host:
//
//	GET  /dev/pull-requests
//	GET  /dev/pull-requests/{id}
//	POST /dev/pull-requests/{id}/{action}?user=<e-mail address>
//
// The actions are approve, needs-work, merge and decline. Nobody has to sign in, so this
// is for development only.
func Handler(pulls *PullRequests) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dev/pull-requests", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, pulls.list())
	})
	mux.HandleFunc("GET /dev/pull-requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		for _, pull := range pulls.list() {
			if strconv.FormatInt(pull.ID, 10) == r.PathValue("id") {
				respond(w, http.StatusOK, pull)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /dev/pull-requests/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		pull, err := pulls.Get(r.Context(), id)
		if err != nil {
			respond(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		email := r.URL.Query().Get("user")
		reviewer := gitops.Reviewer{Slug: email, Email: email}
		switch action := r.PathValue("action"); {
		case (action == "approve" || action == "needs-work") && email == "":
			respond(w, http.StatusBadRequest, map[string]string{"error": "say who with ?user=<e-mail address>"})
			return
		case action == "approve" || action == "needs-work":
			err = pulls.review(r.Context(), id, reviewer, action == "approve")
		case action == "merge":
			_, err = pulls.Merge(r.Context(), id, pull.Version, "Merge pull request #"+r.PathValue("id")+" by hand")
		case action == "decline":
			err = pulls.Decline(r.Context(), id, pull.Version, "")
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			respond(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // The client is gone if this fails.
}
