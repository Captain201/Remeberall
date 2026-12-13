package main

// Library seeds (docs/09 section 11). They reference Statuses and Sections by name so importing remaps them.

import "encoding/json"

type m = map[string]any

func blk(t string, p m) m { return m{"type": t, "params": p} }

func librarySeeds() [][3]string {
	defs := []struct {
		name, desc string
		def        m
	}{
		{"When completed, notify the creator", "Tells whoever created a task when somebody else completes it.", m{
			"triggers":   []m{blk("task.completed", m{})},
			"conditions": m{"op": "not", "items": []m{blk("actor.is", m{"user": "task.creator"})}},
			"actions":    []m{blk("notify.user", m{"who": []string{"task.creator"}, "message": "{task.title} was completed by {user.name}", "level": "low"})}}},
		{"Waiting too long", "Every Monday, comments on tasks that are still in a waiting status and tells the assignee. (Version 0.1.0 can't check how long a task has been waiting.)", m{
			"triggers": []m{blk("schedule.weekly", m{"time": "08:00", "weekdays": []int{1}})},
			"actions": []m{blk("foreach.task", m{
				"filter":  m{"op": "and", "items": []m{blk("task.status_is", m{"type": "waiting"})}},
				"actions": []m{blk("comment.add", m{"text": "Still waiting? Please update this task."}), blk("notify.user", m{"who": []string{"task.assignee"}, "message": "{task.title} is still waiting", "level": "medium"})}})}}},
		{"Overdue escalation", "When a task becomes overdue, tells the assignee and the project Owner.", m{
			"triggers":   []m{blk("date.overdue", m{})},
			"conditions": m{"op": "and", "items": []m{blk("task.has_assignee", m{})}},
			"actions":    []m{blk("notify.user", m{"who": []string{"task.assignee", "project.owner"}, "message": "{task.title} is overdue", "level": "high"})}}},
		{"New task triage", "Tasks created in the Inbox section go to the project Owner with a due date three days out.", m{
			"triggers": []m{blk("task.created", m{"section_id": 0, "section_id_label": "Inbox"})},
			"actions": []m{blk("task.assign", m{"user": "project.owner"}),
				blk("task.set_due", m{"date": m{"mode": "offset", "days": 3, "from": "now"}})}}},
		{"Unblocked ping", "When all of a task's blockers are done, tells the assignee and sets the status back to Not started.", m{
			"triggers": []m{blk("task.unblocked", m{})},
			"actions": []m{blk("notify.user", m{"who": []string{"task.assignee"}, "message": "{task.title} is no longer blocked", "level": "medium"}),
				blk("task.set_status", m{"status_id": 0, "status_id_label": "Not started"})}}},
		{"Move on start", "When a task's status changes to In progress, moves it to the Doing section.", m{
			"triggers": []m{blk("task.status_changed", m{"to_id": 0, "to_id_label": "In progress"})},
			"actions":  []m{blk("task.move_to_section", m{"section_id": 0, "section_id_label": "Doing"})}}},
	}
	out := [][3]string{}
	for _, d := range defs {
		d.def["name"] = d.name
		if _, ok := d.def["conditions"]; !ok {
			d.def["conditions"] = nil
		}
		b, _ := json.Marshal(d.def)
		out = append(out, [3]string{d.name, d.desc, string(b)})
	}
	return out
}
