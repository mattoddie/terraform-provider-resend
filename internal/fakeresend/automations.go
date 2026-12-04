package fakeresend

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// AutomationsCollection holds automations.
const AutomationsCollection = "automations"

// AutomationRunsCollection holds automation runs (see AddAutomationRun).
const AutomationRunsCollection = "automation_runs"

var (
	automationStepTypes = []string{
		"trigger", "send_email", "delay", "wait_for_event", "condition", "contact_update", "contact_delete", "add_to_segment",
	}
	automationConnectionTypes = []string{"default", "condition_met", "condition_not_met", "timeout", "event_received"}
	automationRunStatuses     = []string{"running", "completed", "failed", "cancelled"}
)

const maxAutomationSteps = 150

// registerAutomations serves the automation endpoints, modelling the real
// API:
//
//   - POST /automations takes name, status (enabled or disabled, default
//     disabled), steps (1–150 {key, type, config}, keys unique, types known)
//     and connections ({from, to, type}, from and to naming steps); it
//     returns {object, id};
//   - GET /automations/{id} carries {object, id, name, status, created_at,
//     updated_at, steps, connections}, with keys sorted (stored decoded) and
//     "type": "default" added to untyped connections;
//   - list items carry {id, name, status, created_at, updated_at}; the list
//     takes a status filter;
//   - PATCH changes any of name, status, steps and connections; steps and
//     connections must be sent together;
//   - POST /automations/{id}/stop disables the automation and returns
//     {object, id, status};
//   - POST /automations/{id}/duplicate copies it, disabled, as
//     "<name> (copy)", and returns {object, id};
//   - GET /automations/{id}/runs lists its runs, newest first, filtered by a
//     comma-separated status list; run items carry {id, status, started_at,
//     completed_at, created_at};
//   - POST /automations/{id}/runs/{run_id}/cancel cancels one run (see
//     cancelAutomationRun);
//   - deleting an automation deletes its runs.
func registerAutomations(s *Server) {
	s.Handle(http.MethodPost, "/automations", createAutomation)
	s.Handle(http.MethodGet, "/automations", func(w http.ResponseWriter, r *http.Request, s *Server) {
		status := r.URL.Query().Get("status")
		var items []map[string]any
		for _, a := range s.Collection(AutomationsCollection).List() {
			if status != "" && a["status"] != status {
				continue
			}
			delete(a, "steps")
			delete(a, "connections")
			items = append(items, a)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/automations/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		a, ok := s.Collection(AutomationsCollection).Get(r.PathValue("id"))
		if !ok {
			automationNotFound(w)
			return
		}
		a["object"] = "automation"
		WriteJSON(w, http.StatusOK, a)
	})
	s.Handle(http.MethodPatch, "/automations/{id}", updateAutomation)
	s.Handle(http.MethodDelete, "/automations/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(AutomationsCollection).Delete(id) {
			automationNotFound(w)
			return
		}
		deleteMemberships(s, AutomationRunsCollection, func(m map[string]any) bool { return m["automation_id"] == id })
		WriteJSON(w, http.StatusOK, map[string]any{"object": "automation", "id": id, "deleted": true})
	})
	s.Handle(http.MethodPost, "/automations/{id}/stop", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		a, ok := s.Collection(AutomationsCollection).Get(id)
		if !ok {
			automationNotFound(w)
			return
		}
		a["status"] = "disabled"
		a["updated_at"] = fakeTimestamp()
		s.Collection(AutomationsCollection).Put(id, a)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "automation", "id": id, "status": "disabled"})
	})
	s.Handle(http.MethodPost, "/automations/{id}/duplicate", func(w http.ResponseWriter, r *http.Request, s *Server) {
		a, ok := s.Collection(AutomationsCollection).Get(r.PathValue("id"))
		if !ok {
			automationNotFound(w)
			return
		}
		now := fakeTimestamp()
		a["name"] = fmt.Sprint(a["name"]) + " (copy)"
		a["status"] = "disabled"
		a["created_at"], a["updated_at"] = now, now
		id := s.Collection(AutomationsCollection).Create(a)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "automation", "id": id})
	})
	s.Handle(http.MethodGet, "/automations/{id}/runs", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if _, ok := s.Collection(AutomationsCollection).Get(id); !ok {
			automationNotFound(w)
			return
		}
		var statuses []string
		if q := r.URL.Query().Get("status"); q != "" {
			statuses = strings.Split(q, ",")
			for _, st := range statuses {
				if !slices.Contains(automationRunStatuses, st) {
					validationError("Invalid run status `" + st + "`.").Write(w)
					return
				}
			}
		}
		var items []map[string]any
		for _, run := range s.Collection(AutomationRunsCollection).List() {
			if run["automation_id"] != id || (statuses != nil && !slices.Contains(statuses, fmt.Sprint(run["status"]))) {
				continue
			}
			delete(run, "automation_id")
			items = append(items, run)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodPost, "/automations/{id}/runs/{run_id}/cancel", cancelAutomationRun)
}

// cancelAutomationRun cancels one run, per the API reference: a running or
// quota_exceeded run becomes cancelled (its completed_at set); cancelling a
// cancelled run succeeds and changes nothing; completed, failed and skipped
// runs are a 422 validation_error. A run of another automation is a 404, as
// is an unknown automation. It returns {object: "automation_run", id,
// status}.
func cancelAutomationRun(w http.ResponseWriter, r *http.Request, s *Server) {
	id, runID := r.PathValue("id"), r.PathValue("run_id")
	if _, ok := s.Collection(AutomationsCollection).Get(id); !ok {
		automationNotFound(w)
		return
	}
	c := s.Collection(AutomationRunsCollection)
	run, ok := c.Get(runID)
	if !ok || run["automation_id"] != id {
		WriteError(w, http.StatusNotFound, "not_found", "Automation run not found")
		return
	}
	switch run["status"] {
	case "running", "quota_exceeded":
		run["status"] = "cancelled"
		run["completed_at"] = fakeTimestamp()
		c.Put(runID, run)
	case "cancelled":
	default:
		validationError(fmt.Sprintf("Cannot cancel an automation run with status `%v`.", run["status"])).Write(w)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"object": "automation_run", "id": runID, "status": "cancelled"})
}

// AddAutomationRun adds a run with the given status to an automation and
// returns its id. Runs not running have completed_at set.
func (s *Server) AddAutomationRun(automationID, status string) string {
	now := fakeTimestamp()
	var completed any
	if status != "running" {
		completed = now
	}
	return s.Collection(AutomationRunsCollection).Create(map[string]any{
		"automation_id": automationID, "status": status, "started_at": now, "completed_at": completed, "created_at": now,
	})
}

// SetAutomationConfigDefault makes the fake fill in field with value in every
// step config it stores from now on that lacks it, like an unknown server
// default; nil stops it.
func (s *Server) SetAutomationConfigDefault(field string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value == nil {
		delete(s.automationConfigDefaults, field)
		return
	}
	if s.automationConfigDefaults == nil {
		s.automationConfigDefaults = map[string]any{}
	}
	s.automationConfigDefaults[field] = value
}

// applyConfigDefaults fills in the defaults set with SetAutomationConfigDefault.
func (s *Server) applyConfigDefaults(steps []any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range steps {
		config, ok := st.(map[string]any)["config"].(map[string]any)
		if !ok {
			continue
		}
		for k, v := range s.automationConfigDefaults {
			if _, has := config[k]; !has {
				config[k] = cloneValue(v)
			}
		}
	}
}

func automationNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Automation not found")
}

func fakeTimestamp() string { return time.Now().UTC().Format("2006-01-02 15:04:05.999999-07") }

// automationBody is the JSON body of POST and PATCH /automations.
type automationBody struct {
	Name        *string         `json:"name"`
	Status      *string         `json:"status"`
	Steps       json.RawMessage `json:"steps"`
	Connections json.RawMessage `json:"connections"`
}

// checkGraph validates steps and connections and returns them decoded, adding
// a default connection type.
func checkGraph(rawSteps, rawConnections json.RawMessage) ([]any, []any, *Error) {
	var steps []map[string]any
	if err := json.Unmarshal(rawSteps, &steps); err != nil || steps == nil {
		return nil, nil, validationError("The `steps` field must be an array of steps.")
	}
	if len(steps) < 1 || len(steps) > maxAutomationSteps {
		return nil, nil, validationError(fmt.Sprintf("An automation must have between 1 and %d steps.", maxAutomationSteps))
	}
	keys := map[string]bool{}
	outSteps := make([]any, len(steps))
	for i, st := range steps {
		key, _ := st["key"].(string)
		typ, _ := st["type"].(string)
		if key == "" || keys[key] {
			return nil, nil, validationError(fmt.Sprintf("Step %d must have a unique `key`.", i))
		}
		if !slices.Contains(automationStepTypes, typ) {
			return nil, nil, validationError(fmt.Sprintf("Step %q has an invalid `type` %q.", key, typ))
		}
		keys[key] = true
		config := st["config"]
		if config == nil {
			config = map[string]any{}
		}
		outSteps[i] = map[string]any{"key": key, "type": typ, "config": config}
	}
	var conns []map[string]any
	if err := json.Unmarshal(rawConnections, &conns); err != nil || conns == nil {
		return nil, nil, validationError("The `connections` field must be an array of connections.")
	}
	outConns := make([]any, len(conns))
	for i, c := range conns {
		from, _ := c["from"].(string)
		to, _ := c["to"].(string)
		typ, _ := c["type"].(string)
		if typ == "" {
			typ = "default"
		}
		if !keys[from] || !keys[to] {
			return nil, nil, validationError(fmt.Sprintf("Connection %d must connect two steps of the automation.", i))
		}
		if !slices.Contains(automationConnectionTypes, typ) {
			return nil, nil, validationError(fmt.Sprintf("Connection %d has an invalid `type` %q.", i, typ))
		}
		outConns[i] = map[string]any{"from": from, "to": to, "type": typ}
	}
	return outSteps, outConns, nil
}

func checkAutomationStatus(status *string) *Error {
	if status != nil && *status != "enabled" && *status != "disabled" {
		return validationError("The `status` field must be `enabled` or `disabled`.")
	}
	return nil
}

func createAutomation(w http.ResponseWriter, r *http.Request, s *Server) {
	var b automationBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	if apiErr := checkAutomationStatus(b.Status); apiErr != nil {
		apiErr.Write(w)
		return
	}
	steps, conns, apiErr := checkGraph(b.Steps, b.Connections)
	if apiErr != nil {
		apiErr.Write(w)
		return
	}
	s.applyConfigDefaults(steps)
	status := "disabled"
	if b.Status != nil {
		status = *b.Status
	}
	now := fakeTimestamp()
	id := s.Collection(AutomationsCollection).Create(map[string]any{
		"name": *b.Name, "status": status, "steps": steps, "connections": conns, "created_at": now, "updated_at": now,
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "automation", "id": id})
}

func updateAutomation(w http.ResponseWriter, r *http.Request, s *Server) {
	id := r.PathValue("id")
	a, ok := s.Collection(AutomationsCollection).Get(id)
	if !ok {
		automationNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b automationBody
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if (len(b.Steps) == 0) != (len(b.Connections) == 0) {
		validationError("The `steps` and `connections` fields must be sent together.").Write(w)
		return
	}
	if b.Name != nil {
		if strings.TrimSpace(*b.Name) == "" {
			validationError("The `name` field must not be empty.").Write(w)
			return
		}
		a["name"] = *b.Name
	}
	if apiErr := checkAutomationStatus(b.Status); apiErr != nil {
		apiErr.Write(w)
		return
	}
	if b.Status != nil {
		a["status"] = *b.Status
	}
	if len(b.Steps) > 0 {
		steps, conns, apiErr := checkGraph(b.Steps, b.Connections)
		if apiErr != nil {
			apiErr.Write(w)
			return
		}
		s.applyConfigDefaults(steps)
		a["steps"], a["connections"] = steps, conns
	}
	a["updated_at"] = fakeTimestamp()
	s.Collection(AutomationsCollection).Put(id, a)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "automation", "id": id})
}
