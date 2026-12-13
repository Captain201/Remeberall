package main

// Automation registry (docs/09 section 3 and 7): every Trigger, Condition and Action is one Def.
// The registry is sent to the browser as JSON; the editor builds its forms from Params. Adding a block means
// adding one Def here and its behaviour in autorun.go; no UI change is needed.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const maxSubtaskDepth = 5

type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

type Param struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"` // status section user user_or_ref users field field_value date_offset text text_template number bool enum project automation weekdays time conditions
	Required bool     `json:"required,omitempty"`
	Options  []Option `json:"options,omitempty"`
	Default  any      `json:"default,omitempty"`
	Help     string   `json:"help,omitempty"`
	Scope    string   `json:"scope,omitempty"` // "project" or "personal": shown only there. Empty = both.
}

type Def struct {
	Type       string   `json:"type"`
	Label      string   `json:"label"`
	Category   string   `json:"category"`
	Params     []Param  `json:"params"`
	Provides   []string `json:"provides,omitempty"` // triggers
	Needs      []string `json:"needs,omitempty"`    // conditions and actions
	Hidden     bool     `json:"hidden,omitempty"`
	NoPersonal bool     `json:"no_personal,omitempty"` // needs a Project, so not offered in "My automations" (none today)
	Sentence   string   `json:"sentence"`              // preview text, {param} placeholders
	PLabel     string   `json:"personal_label,omitempty"`    // wording in "My automations", where "this project" has no meaning
	PSentence  string   `json:"personal_sentence,omitempty"` // preview text in "My automations"
}

var statusTypeOpts = []Option{{"open", "Open"}, {"waiting", "Waiting"}, {"done", "Done"}}
var cmpOpts = []Option{{"before", "is before"}, {"after", "is after"}, {"on", "is on"}, {"none", "is empty"}}

func P(name, label, kind string, req bool) Param {
	return Param{Name: name, Label: label, Kind: kind, Required: req}
}

var taskCtx = []string{"task"}

var triggerDefs = []Def{
	{Type: "task.created", Label: "Task is created in this project", Category: "Task", Provides: []string{"task"}, Sentence: "a task is created", PLabel: "A task of mine is created", PSentence: "a task of mine is created", Params: []Param{{Name: "section_id", Label: "In section", Kind: "section", Scope: "project"}}},
	{Type: "task.added_to_project", Label: "Task is added to this project", Category: "Task", Provides: []string{"task", "section"}, Sentence: "a task is added to this project", PLabel: "One of my tasks is added to a project", PSentence: "one of my tasks is added to a project",
		Params: []Param{{Name: "section_id", Label: "In section", Kind: "section", Scope: "project"}, {Name: "project_id", Label: "In project (empty = any project)", Kind: "project", Scope: "personal"}}},
	{Type: "task.moved_to_section", Label: "Task moves to a section", Category: "Task", Provides: []string{"task", "section"}, Sentence: "a task moves to {section_id}", PLabel: "Task moves to one of my sections", Params: []Param{P("section_id", "Section", "section", true)}},
	{Type: "task.status_changed", Label: "Status changes", Category: "Task", Provides: []string{"task", "status"}, Sentence: "status changes", Params: []Param{P("from_id", "From", "status", false), P("to_id", "To", "status", false), {Name: "to_type", Label: "Or to a status of type", Kind: "enum", Options: statusTypeOpts}}},
	{Type: "task.completed", Label: "Task is completed", Category: "Task", Provides: []string{"task"}, Sentence: "a task is completed"},
	{Type: "task.reopened", Label: "Task is reopened", Category: "Task", Provides: []string{"task"}, Sentence: "a task is reopened"},
	{Type: "task.assigned", Label: "Assignee changes", Category: "People", Provides: []string{"task", "user"}, Sentence: "the assignee changes", Params: []Param{P("to", "Assigned to", "user_or_ref", false), P("unassigned", "Only when unassigned", "bool", false)}},
	{Type: "task.due_changed", Label: "Due date changes", Category: "Task", Provides: []string{"task"}, Sentence: "the due date changes"},
	{Type: "task.field_changed", Label: "Custom field changes", Category: "Task", Provides: []string{"task"}, Sentence: "{field_id} changes", Params: []Param{P("field_id", "Field", "field", true), P("to", "To value", "field_value", false)}},
	{Type: "task.unblocked", Label: "All blockers of a task are done", Category: "Task", Provides: []string{"task"}, Sentence: "a task is unblocked"},
	{Type: "task.milestone_reached", Label: "A milestone is completed", Category: "Task", Provides: []string{"task"}, Sentence: "a milestone is completed"},
	{Type: "comment.added", Label: "Comment is added", Category: "Comments", Provides: []string{"task", "comment", "user"}, Sentence: "a comment is added", Params: []Param{P("by", "By", "user_or_ref", false), P("mentions", "Only if it mentions someone", "bool", false)}},
	{Type: "comment.mention", Label: "Someone is @-mentioned", Category: "Comments", Provides: []string{"task", "comment", "user"}, Sentence: "someone is mentioned", Params: []Param{P("user", "Mentioned user", "user_or_ref", false)}},
	{Type: "file.linked", Label: "A Drive file is linked", Category: "Files", Provides: []string{"task"}, Sentence: "a Drive file is linked"},
	{Type: "email.reply", Label: "A reply arrives on a linked email", Category: "Files", Provides: []string{"task"}, Sentence: "a reply arrives on a linked email"},
	{Type: "date.due_in", Label: "Due date is N days away", Category: "Date", Provides: []string{"task"}, Sentence: "a task is due in {days} days", Params: []Param{{Name: "days", Label: "Days (0 = today)", Kind: "number", Required: true, Default: 0}}},
	{Type: "date.overdue", Label: "Task becomes overdue", Category: "Date", Provides: []string{"task"}, Sentence: "a task becomes overdue"},
	{Type: "date.start_in", Label: "Start date is N days away", Category: "Date", Provides: []string{"task"}, Sentence: "a task starts in {days} days", Params: []Param{{Name: "days", Label: "Days (0 = today)", Kind: "number", Required: true, Default: 0}}},
	{Type: "schedule.daily", Label: "Every day at a time", Category: "Date", Sentence: "every day at {time}", Params: []Param{{Name: "time", Label: "Time", Kind: "time", Required: true, Default: "08:00"}}},
	{Type: "schedule.weekly", Label: "On chosen days at a time", Category: "Date", Sentence: "on {weekdays} at {time}", Params: []Param{{Name: "time", Label: "Time", Kind: "time", Required: true, Default: "08:00"}, {Name: "weekdays", Label: "Days", Kind: "weekdays", Required: true}}},
}

var conditionDefs = []Def{
	{Type: "task.status_is", Label: "Status is", Category: "Task", Needs: taskCtx, Sentence: "status is {status_id}", Params: []Param{P("status_id", "Status", "status", false), {Name: "type", Label: "Or of type", Kind: "enum", Options: statusTypeOpts}}},
	{Type: "task.in_section", Label: "Task is in a section", Category: "Task", Needs: taskCtx, Sentence: "the task is in {section_id}", PLabel: "Task is in one of my sections", Params: []Param{P("section_id", "Section", "section", true)}},
	{Type: "task.assignee_is", Label: "Assignee is", Category: "People", Needs: taskCtx, Sentence: "the assignee is {user}", Params: []Param{P("user", "Person (empty = nobody)", "user_or_ref", false)}},
	{Type: "task.has_assignee", Label: "Has an assignee", Category: "People", Needs: taskCtx, Sentence: "the task has an assignee"},
	{Type: "task.due_is", Label: "Due date is", Category: "Task", Needs: taskCtx, Sentence: "the due date {cmp}", Params: []Param{{Name: "cmp", Label: "Compare", Kind: "enum", Required: true, Options: cmpOpts}, P("date", "Date", "date_offset", false)}},
	{Type: "task.overdue", Label: "Is overdue", Category: "Task", Needs: taskCtx, Sentence: "the task is overdue"},
	{Type: "task.field_is", Label: "Custom field is", Category: "Task", Needs: taskCtx, Sentence: "{field_id} is {value}", Params: []Param{P("field_id", "Field", "field", true), P("value", "Value", "field_value", false)}},
	{Type: "task.is_milestone", Label: "Is a milestone", Category: "Task", Needs: taskCtx, Sentence: "the task is a milestone"},
	{Type: "task.has_subtasks", Label: "Has open subtasks", Category: "Task", Needs: taskCtx, Sentence: "the task has open subtasks"},
	{Type: "task.is_subtask", Label: "Is a subtask", Category: "Task", Needs: taskCtx, Sentence: "the task is a subtask"},
	{Type: "task.blocked", Label: "Has open blockers", Category: "Task", Needs: taskCtx, Sentence: "the task is blocked"},
	{Type: "task.in_other_project", Label: "Is also in another project", Category: "Project", Needs: taskCtx, Sentence: "the task is also in another project"},
	{Type: "task.has_files", Label: "Has files", Category: "Files", Needs: taskCtx, Sentence: "the task has files"},
	{Type: "task.has_thread", Label: "Has linked emails", Category: "Files", Needs: taskCtx, Sentence: "the task has linked emails"},
	{Type: "actor.is", Label: "Triggered by", Category: "People", Sentence: "triggered by {user}", Params: []Param{P("user", "Person", "user_or_ref", false), {Name: "who", Label: "Or by", Kind: "enum", Options: []Option{{"person", "a person"}, {"automation", "an automation"}}}}},
	{Type: "time.is", Label: "Time window", Category: "Date", Sentence: "it is within the time window", Params: []Param{P("weekdays", "Days", "weekdays", false), {Name: "from", Label: "From", Kind: "time", Default: "00:00"}, {Name: "to", Label: "To", Kind: "time", Default: "23:59"}}},
}

var actionDefs = []Def{
	{Type: "task.set_status", Label: "Set status", Category: "Task", Needs: taskCtx, Sentence: "set status to {status_id}", Params: []Param{P("status_id", "Status", "status", true)}},
	{Type: "task.assign", Label: "Assign to", Category: "People", Needs: taskCtx, Sentence: "assign to {user}", Params: []Param{P("user", "Person (empty = nobody)", "user_or_ref", false)}},
	{Type: "task.set_due", Label: "Set due date", Category: "Task", Needs: taskCtx, Sentence: "set the due date", Params: []Param{P("date", "Date", "date_offset", true)}},
	{Type: "task.set_start", Label: "Set start date", Category: "Task", Needs: taskCtx, Sentence: "set the start date", Params: []Param{P("date", "Date", "date_offset", true)}},
	{Type: "task.set_field", Label: "Set custom field", Category: "Task", Needs: taskCtx, Sentence: "set {field_id} to {value}", Params: []Param{P("field_id", "Field", "field", true), P("value", "Value", "field_value", false)}},
	{Type: "task.move_to_section", Label: "Move to section", Category: "Task", Needs: taskCtx, Sentence: "move to {section_id}", PLabel: "Move to one of my sections", Params: []Param{P("section_id", "Section", "section", true)}},
	{Type: "task.add_to_project", Label: "Also place in project", Category: "Project", Needs: taskCtx, Sentence: "also place in {project_id}", Params: []Param{P("project_id", "Project", "project", true), P("section_id", "Section (optional)", "section", false)}},
	{Type: "task.remove_from_project", Label: "Remove from project", Category: "Project", Needs: taskCtx, Sentence: "remove from {project_id}", Params: []Param{P("project_id", "Project", "project", true)}},
	{Type: "task.create_subtask", Label: "Create subtask", Category: "Task", Needs: taskCtx, Sentence: "create the subtask '{title}'", Params: []Param{P("title", "Title", "text_template", true), P("assignee", "Assignee", "user_or_ref", false), P("due", "Due", "date_offset", false), P("status_id", "Status", "status", false)}},
	{Type: "task.create", Label: "Create task in this project", Category: "Task", Sentence: "create the task '{title}'", PLabel: "Create a personal task", Params: []Param{P("title", "Title", "text_template", true), P("section_id", "Section", "section", false), P("assignee", "Assignee", "user_or_ref", false), P("due", "Due", "date_offset", false)}},
	{Type: "task.complete_subtasks", Label: "Complete all subtasks", Category: "Task", Needs: taskCtx, Sentence: "complete all subtasks"},
	{Type: "task.add_follower", Label: "Add follower", Category: "People", Needs: taskCtx, Sentence: "add {user} as a follower", Params: []Param{P("user", "Person", "user_or_ref", true)}},
	{Type: "comment.add", Label: "Add comment", Category: "Comments", Needs: taskCtx, Sentence: "add the comment '{text}'", Params: []Param{P("text", "Comment", "text_template", true)}},
	{Type: "notify.user", Label: "Notify", Category: "Notify", Sentence: "notify {who}", Params: []Param{P("who", "Who", "users", true), P("message", "Message", "text_template", true), {Name: "level", Label: "Level", Kind: "enum", Default: "medium", Options: []Option{{"low", "Low"}, {"medium", "Medium"}, {"high", "High"}}}}},
	{Type: "task.delete", Label: "Move to Trash", Category: "Task", Needs: taskCtx, Sentence: "move the task to Trash", Params: []Param{{Name: "confirm", Label: "I understand this moves the task to the Trash", Kind: "bool", Required: true}}},
	{Type: "foreach.task", Label: "For each task matching…", Category: "Project", Sentence: "for each matching task", PLabel: "For each of my tasks matching…", PSentence: "for each of my tasks that matches", Params: []Param{{Name: "filter", Label: "Tasks where", Kind: "conditions"}, {Name: "actions", Label: "Do", Kind: "actions", Required: true}}},
	{Type: "automation.enable", Label: "Enable or disable an automation", Category: "Project", Sentence: "enable/disable {automation_id}", PLabel: "Enable or disable one of my automations", Params: []Param{P("automation_id", "Automation", "automation", true), P("enabled", "Enabled", "bool", false)}},
	{Type: "wait", Label: "Wait", Category: "Project", Hidden: true, Sentence: "wait", Params: []Param{P("n", "How long", "number", true)}},
}

var (
	trigByType = map[string]*Def{}
	condByType = map[string]*Def{}
	actByType  = map[string]*Def{}
)

// Blocks that only make sense inside a Project. Every block now has a My automations equivalent (sections mean the
// person's My Tasks sections there), so this is empty; add a type here if a future block truly needs a Project.
var projectOnly = map[string]bool{}

func needsProject(d *Def) bool { return projectOnly[d.Type] }

func init() {
	for i := range triggerDefs {
		triggerDefs[i].NoPersonal = needsProject(&triggerDefs[i])
	}
	for i := range conditionDefs {
		conditionDefs[i].NoPersonal = needsProject(&conditionDefs[i])
	}
	for i := range actionDefs {
		actionDefs[i].NoPersonal = needsProject(&actionDefs[i])
	}
	for i := range triggerDefs {
		trigByType[triggerDefs[i].Type] = &triggerDefs[i]
	}
	for i := range conditionDefs {
		condByType[conditionDefs[i].Type] = &conditionDefs[i]
	}
	for i := range actionDefs {
		actByType[actionDefs[i].Type] = &actionDefs[i]
	}
}

var userRefs = []Option{{"task.assignee", "the task's assignee"}, {"task.creator", "the task's creator"}, {"project.owner", "the project's owner"},
	{"actor", "whoever triggered it"}, {"comment.author", "the comment's author"}, {"mentioned", "the people mentioned"}}

func autoRegistryJSON() any {
	vis := func(in []Def) []Def {
		out := []Def{}
		for _, d := range in {
			if !d.Hidden {
				out = append(out, d)
			}
		}
		return out
	}
	return map[string]any{"triggers": vis(triggerDefs), "conditions": vis(conditionDefs), "actions": vis(actionDefs), "user_refs": userRefs,
		"tokens": []string{"task.title", "task.due", "task.assignee", "task.link", "project.name", "user.name", "comment.text", "status.name"},
		"limits": map[string]int{"actions": 20, "conditions": 30, "depth": 3}}
}

// ---------- validator ----------

type Block struct {
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}
type Group struct {
	Op    string            `json:"op"`
	Items []json.RawMessage `json:"items"`
}

var tokenRe = regexp.MustCompile(`\{([a-z_.]+)\}`)
var knownTokens = map[string]bool{"task.title": true, "task.due": true, "task.assignee": true, "task.link": true, "project.name": true, "user.name": true, "comment.text": true, "status.name": true}

type Issues struct {
	Errors    []string // block saving
	Attention []string // unresolved references: saved, but the Automation cannot be enabled
}

func (is *Issues) err(f string, a ...any)  { is.Errors = append(is.Errors, fmt.Sprintf(f, a...)) }
func (is *Issues) attn(f string, a ...any) { is.Attention = append(is.Attention, fmt.Sprintf(f, a...)) }

func pInt(m map[string]any, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64: // event data built in Go (not JSON round-tripped) carries native ints
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}
func pStr(m map[string]any, k string) string { s, _ := m[k].(string); return s }

type valCtx struct {
	cx      *Cx
	project int64
	is      *Issues
	provide map[string]bool // intersection of what all triggers provide
	count   int
	owner   string // whose My Tasks sections and automations a personal (project 0) automation refers to
}

func (v *valCtx) checkParams(kind string, d *Def, params map[string]any) {
	for _, p := range d.Params {
		val, has := params[p.Name]
		empty := !has || val == nil || val == "" || val == float64(0) && p.Kind != "number"
		switch p.Kind {
		case "status":
			if id := pInt(params, p.Name); id != 0 {
				if r := v.cx.q1("SELECT 1 AS x FROM statuses WHERE id=? AND retired=0", id); r == nil {
					v.is.attn("%s: %s no longer exists", d.Label, p.Label)
				}
			} else if p.Required && !(kind == "condition" && pStr(params, "type") != "") {
				v.is.attn("%s: choose a %s", d.Label, strings.ToLower(p.Label))
			}
		case "section":
			if id := pInt(params, p.Name); id != 0 {
				switch {
				case d.Type == "task.add_to_project": // the section belongs to the project chosen in the same block
					if target := pInt(params, "project_id"); target != 0 && v.cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", id, target) == nil {
						v.is.attn("%s: that section isn't in the chosen project", d.Label)
					}
				case v.project == 0: // My automations: one of the owner's My Tasks sections
					if v.cx.q1("SELECT 1 AS x FROM my_sections WHERE id=? AND user_id=?", id, v.owner) == nil {
						v.is.attn("%s: that isn't one of your My Tasks sections", d.Label)
					}
				default:
					if r := v.cx.q1("SELECT 1 AS x FROM sections WHERE id=? AND project_id=?", id, v.project); r == nil {
						v.is.attn("%s: that section isn't in this project", d.Label)
					}
				}
			} else if p.Required {
				v.is.attn("%s: choose a section", d.Label)
			}
		case "field":
			if id := pInt(params, p.Name); id != 0 {
				if v.cx.q1("SELECT 1 AS x FROM fields WHERE id=? AND retired=0", id) == nil {
					v.is.attn("%s: that field no longer exists", d.Label)
				}
			} else if p.Required {
				v.is.attn("%s: choose a field", d.Label)
			}
		case "project":
			if id := pInt(params, p.Name); id != 0 {
				if v.cx.q1("SELECT 1 AS x FROM projects WHERE id=? AND deleted_at IS NULL", id) == nil {
					v.is.attn("%s: that project no longer exists", d.Label)
				}
			} else if p.Required {
				v.is.attn("%s: choose a project", d.Label)
			}
		case "automation":
			if v.project == 0 { // My automations: only the owner's own
				if id := pInt(params, p.Name); id == 0 || v.cx.q1("SELECT 1 AS x FROM automations WHERE id=? AND project_id=0 AND created_by=?", id, v.owner) == nil {
					v.is.attn("%s: choose one of your automations", d.Label)
				}
			} else if id := pInt(params, p.Name); id == 0 || v.cx.q1("SELECT 1 AS x FROM automations WHERE id=? AND project_id=?", id, v.project) == nil {
				v.is.attn("%s: choose an automation in this project", d.Label)
			}
		case "user", "user_or_ref":
			if s := pStr(params, p.Name); s != "" {
				isRef := false
				for _, r := range userRefs {
					if r.Value == s {
						isRef = true
					}
				}
				if !isRef && v.cx.userRow(s) == nil {
					v.is.attn("%s: that person hasn't signed in to Remeberall", d.Label)
				}
			} else if p.Required && d.Type != "task.assign" {
				v.is.attn("%s: choose who", d.Label)
			}
		case "users":
			l, _ := val.([]any)
			if p.Required && len(l) == 0 {
				v.is.err("%s: choose who to notify", d.Label)
			}
		case "text", "text_template":
			s := pStr(params, p.Name)
			if p.Required && strings.TrimSpace(s) == "" {
				v.is.err("%s: %s can't be empty", d.Label, strings.ToLower(p.Label))
			}
			if len([]rune(s)) > 2000 {
				v.is.err("%s: %s is too long", d.Label, strings.ToLower(p.Label))
			}
			if p.Kind == "text_template" {
				for _, m := range tokenRe.FindAllStringSubmatch(s, -1) {
					if !knownTokens[m[1]] {
						v.is.err("%s: unknown placeholder {%s}", d.Label, m[1])
					}
				}
			}
		case "number":
			if _, ok := val.(float64); p.Required && !ok {
				v.is.err("%s: enter a number", d.Label)
			}
		case "time":
			if s := pStr(params, p.Name); s != "" || p.Required {
				if len(s) != 5 || s[2] != ':' {
					v.is.err("%s: use a time like 08:30", d.Label)
				}
			}
		case "weekdays":
			if l, _ := val.([]any); p.Required && len(l) == 0 {
				v.is.err("%s: choose at least one day", d.Label)
			}
		case "date_offset":
			if m, ok := val.(map[string]any); ok {
				switch pStr(m, "mode") {
				case "today":
				case "fixed":
					if !validDate(pStr(m, "date")) {
						v.is.err("%s: use a real date", d.Label)
					}
				case "offset":
					if _, ok := m["days"].(float64); !ok {
						v.is.err("%s: enter the number of days", d.Label)
					}
				default:
					v.is.err("%s: choose a date", d.Label)
				}
			} else if p.Required {
				v.is.err("%s: choose a date", d.Label)
			}
		case "bool":
			if d.Type == "task.delete" && !(val == true) {
				v.is.err("Tick the box to confirm moving tasks to the Trash")
			}
		case "enum":
			if empty && p.Required {
				v.is.err("%s: choose %s", d.Label, strings.ToLower(p.Label))
			}
		}
	}
}

func (v *valCtx) needs(d *Def, what string) {
	for _, n := range d.Needs {
		if !v.provide[n] {
			v.is.err("%s needs a %s, which the chosen trigger doesn't provide", d.Label, n)
		}
	}
	_ = what
}

func (v *valCtx) conditions(raw json.RawMessage, depth int) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return
	}
	var g Group
	if json.Unmarshal(raw, &g) == nil && g.Op != "" {
		if depth > 3 {
			v.is.err("Conditions can only be nested 3 groups deep")
			return
		}
		if g.Op != "and" && g.Op != "or" && g.Op != "not" {
			v.is.err("Unknown condition group")
			return
		}
		if g.Op == "not" && len(g.Items) != 1 {
			v.is.err("'None of' holds exactly one condition or group")
		}
		for _, it := range g.Items {
			v.conditions(it, depth+1)
		}
		return
	}
	var b Block
	if json.Unmarshal(raw, &b) != nil || condByType[b.Type] == nil {
		v.is.err("Unknown condition")
		return
	}
	v.count++
	if v.count > 30 {
		v.is.err("At most 30 conditions")
		return
	}
	d := condByType[b.Type]
	v.needs(d, "condition")
	if b.Params == nil {
		b.Params = map[string]any{}
	}
	v.checkParams("condition", d, b.Params)
}

func (v *valCtx) actions(list []Block, nested bool) {
	for _, b := range list {
		d := actByType[b.Type]
		if d == nil {
			v.is.err("Unknown action %q", b.Type)
			continue
		}
		if b.Params == nil {
			b.Params = map[string]any{}
		}
		if b.Type == "foreach.task" {
			if nested {
				v.is.err("'For each task' can't be nested")
				continue
			}
			if len(v.provide) != 0 && v.provide["task"] {
				v.is.err("'For each task' is for schedule triggers: the trigger already provides a task")
			}
			if f, ok := b.Params["filter"]; ok && f != nil {
				fb, _ := json.Marshal(f)
				save := v.provide
				v.provide = map[string]bool{"task": true}
				v.conditions(fb, 1)
				v.provide = save
			}
			var inner []Block
			ib, _ := json.Marshal(b.Params["actions"])
			json.Unmarshal(ib, &inner)
			if len(inner) == 0 {
				v.is.err("'For each task' needs at least one action")
			}
			save := v.provide
			v.provide = map[string]bool{"task": true}
			v.actions(inner, true)
			v.provide = save
			continue
		}
		v.needs(d, "action")
		v.checkParams("action", d, b.Params)
	}
}

// loopPairs: an action that changes exactly what the trigger watches, with no condition, is rejected (docs/09 4.8).
var loopPairs = map[string]string{"task.status_changed": "task.set_status", "task.assigned": "task.assign", "task.due_changed": "task.set_due",
	"task.moved_to_section": "task.move_to_section", "task.field_changed": "task.set_field"}

// validateAuto checks a definition; project is the Automation's Project.
func (cx *Cx) validateAuto(project int64, name string, trigs []Block, cond json.RawMessage, acts []Block) *Issues {
	is := &Issues{}
	if len([]rune(strings.TrimSpace(name))) < 1 || len([]rune(name)) > 100 {
		is.err("Give the automation a name (up to 100 characters)")
	}
	if len(trigs) == 0 {
		is.err("Add at least one trigger")
	}
	if len(acts) == 0 {
		is.err("Add at least one action")
	}
	if len(acts) > 20 {
		is.err("At most 20 actions")
	}
	v := &valCtx{cx: cx, project: project, is: is, owner: cx.actor}
	var provide map[string]bool
	for _, t := range trigs {
		d := trigByType[t.Type]
		if d == nil {
			is.err("Unknown trigger %q", t.Type)
			continue
		}
		if project == 0 && d.NoPersonal {
			is.err("%s needs a project, so it can't be used in My automations", d.Label)
			continue
		}
		if t.Params == nil {
			t.Params = map[string]any{}
		}
		v.checkParams("trigger", d, t.Params)
		set := map[string]bool{}
		for _, p := range d.Provides {
			set[p] = true
		}
		if provide == nil {
			provide = set
		} else {
			for k := range provide {
				if !set[k] {
					delete(provide, k)
				}
			}
		}
	}
	if provide == nil {
		provide = map[string]bool{}
	}
	v.provide = provide
	v.conditions(cond, 1)
	v.actions(acts, false)
	cs := strings.TrimSpace(string(cond))
	if cs == "" || cs == "null" {
		for _, t := range trigs {
			for _, a := range acts {
				if loopPairs[t.Type] == a.Type {
					is.err("This would run itself over and over: when '%s', it changes the same thing. Add a condition that can become false.", trigByType[t.Type].Label)
				}
			}
		}
	}
	return is
}
