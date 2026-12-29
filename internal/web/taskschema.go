package web

import (
	"net/http"

	"github.com/stride-ground/mhy-signin/internal/pluginhost"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func tasksOrBuiltin(manifest pluginapi.Manifest, kind string) *pluginapi.ManifestTasks {
	if manifest.Tasks != nil {
		return manifest.Tasks
	}
	return pluginhost.BuiltinTasks(kind)
}

func (s *Server) taskSchemaForAccount(accountID int64) map[string]any {
	out := map[string]any{}
	for _, kind := range []string{"bbs", "game.cn"} {
		tasks := pluginhost.BuiltinTasks(kind)
		if sel, ok := s.selectionForAccount(accountID, kind); ok {
			if manifest, _, valid := s.manifestForSelection(sel); valid {
				tasks = tasksOrBuiltin(manifest, kind)
			}
		}
		out[kind] = tasks
	}
	return out
}

func (s *Server) accountOutWithSchema(account store.Account) map[string]any {
	out := accountOut(s.box, account)
	out["task_schema"] = s.taskSchemaForAccount(account.ID)
	out["proxy_assignments"] = s.accountProxyAssignmentsOut(account.ID)
	return out
}

func (s *Server) taskSchema(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	writeJSON(w, 200, s.taskSchemaForAccount(0))
}
