package main

// Trash: soft-deleted Tasks and Projects, listing, restore (via commands) and purge (docs/03 section on trash).

import (
	"net/http"
	"strconv"
	"time"
)

// purgeTask removes a Task, its Subtasks and everything hanging off them for good.
func purgeTask(cx *Cx, id int64) {
	cte := "WITH RECURSIVE d(id) AS (SELECT ? UNION SELECT t.id FROM tasks t JOIN d ON t.parent_id=d.id) "
	rows, _ := cx.c.Query(cte+"SELECT stored FROM attachments WHERE task_id IN (SELECT id FROM d)", id)
	for _, r := range rows {
		if r.Str("stored") != "" {
			cx.rmFiles = append(cx.rmFiles, r.Str("stored"))
		}
	}
	fanTask(cx.c, id) // let any open browser drop it
	for _, q := range []string{
		"DELETE FROM comment_mentions WHERE comment_id IN (SELECT id FROM comments WHERE task_id IN (SELECT id FROM d))",
		"DELETE FROM comments WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM attachments WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM linked_files WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM linked_threads WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM placements WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM deps WHERE blocker_id IN (SELECT id FROM d) OR dependent_id IN (SELECT id FROM d)",
		"DELETE FROM task_collaborators WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM followers WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM field_values WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM my_slots WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM notifications WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM trigger_marks WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM activity WHERE task_id IN (SELECT id FROM d)",
		"DELETE FROM tasks WHERE id IN (SELECT id FROM d)",
	} {
		cx.exec(cte+q, id)
	}
}

func purgeProject(cx *Cx, id int64) {
	fanProject(cx.c, id)
	rows, _ := cx.c.Query(`SELECT task_id FROM placements WHERE project_id=? AND task_id NOT IN (SELECT task_id FROM placements WHERE project_id<>?)`, id, id)
	for _, r := range rows {
		purgeTask(cx, r.Int("task_id"))
	}
	cx.exec("DELETE FROM placements WHERE project_id=?", id)
	nrows, _ := cx.c.Query("SELECT stored FROM attachments WHERE note_id IN (SELECT id FROM project_notes WHERE project_id=?)", id)
	for _, r := range nrows {
		if r.Str("stored") != "" {
			cx.rmFiles = append(cx.rmFiles, r.Str("stored"))
		}
	}
	cx.exec("DELETE FROM attachments WHERE note_id IN (SELECT id FROM project_notes WHERE project_id=?)", id)
	cx.exec("DELETE FROM linked_files WHERE note_id IN (SELECT id FROM project_notes WHERE project_id=?)", id)
	cx.exec("DELETE FROM linked_threads WHERE note_id IN (SELECT id FROM project_notes WHERE project_id=?)", id)
	cx.exec("DELETE FROM project_notes WHERE project_id=?", id)
	cx.exec("DELETE FROM automation_runs WHERE automation_id IN (SELECT id FROM automations WHERE project_id=?)", id)
	cx.exec("DELETE FROM trigger_marks WHERE automation_id IN (SELECT id FROM automations WHERE project_id=?)", id)
	for _, t := range []string{"automations", "sections", "project_fields", "project_collaborators", "saved_filters", "stars"} {
		cx.exec("DELETE FROM "+t+" WHERE project_id=?", id)
	}
	cx.exec("DELETE FROM activity WHERE project_id=?", id)
	cx.exec("DELETE FROM projects WHERE id=?", id)
}

// purgeExpiredTrash runs daily: anything trashed longer than TRASH_DAYS goes for good.
func (a *App) purgeExpiredTrash() (n int) {
	cut := time.Now().AddDate(0, 0, -a.cfg.TrashDays).UTC().Format(time.RFC3339)
	var tasks, projs []int64
	a.db.Do(func(c *Conn) error {
		rows, _ := c.Query(`SELECT id FROM tasks WHERE deleted_at IS NOT NULL AND deleted_at<? AND (parent_id IS NULL OR parent_id NOT IN (SELECT id FROM tasks WHERE deleted_at IS NOT NULL))`, cut)
		for _, r := range rows {
			tasks = append(tasks, r.Int("id"))
		}
		rows, _ = c.Query("SELECT id FROM projects WHERE deleted_at IS NOT NULL AND deleted_at<?", cut)
		for _, r := range rows {
			projs = append(projs, r.Int("id"))
		}
		return nil
	})
	if len(tasks)+len(projs) == 0 {
		return 0
	}
	var cx *Cx
	a.db.Tx(func(c *Conn) error {
		cx = a.newCx(c, &User{ID: "system", Name: "System", Access: "editor"}, true, nil)
		for _, p := range projs {
			purgeProject(cx, p)
			n++
		}
		for _, t := range tasks {
			if cx.q1("SELECT 1 AS x FROM tasks WHERE id=?", t) != nil {
				purgeTask(cx, t)
				n++
			}
		}
		return nil
	})
	if cx != nil {
		a.afterCommit(cx)
	}
	return n
}

// handleTrash: GET /api/trash. A User sees what they trashed or own; Admins see everything.
func (a *App) handleTrash(w http.ResponseWriter, r *http.Request, u *User) {
	out := map[string]any{"tasks": []Row{}, "projects": []Row{}, "days": a.cfg.TrashDays}
	a.db.Do(func(c *Conn) error {
		pq := "SELECT id,name,owner_id,deleted_at FROM projects WHERE deleted_at IS NOT NULL"
		args := []any{}
		if !u.Admin {
			pq += " AND owner_id=?"
			args = append(args, u.ID)
		}
		ps, _ := c.Query(pq+" ORDER BY deleted_at DESC LIMIT 200", args...)
		tq := `SELECT t.id,t.title,t.deleted_at,t.parent_id FROM tasks t WHERE t.deleted_at IS NOT NULL
			AND (t.parent_id IS NULL OR t.parent_id NOT IN (SELECT id FROM tasks WHERE deleted_at IS NOT NULL))`
		targs := []any{}
		if !u.Admin {
			tq += ` AND (t.creator_id=? OR t.assignee_id=? OR t.owner_id=? OR EXISTS(SELECT 1 FROM placements pl JOIN projects p ON p.id=pl.project_id
				WHERE pl.task_id=t.id AND (p.owner_id=? OR EXISTS(SELECT 1 FROM project_collaborators c WHERE c.project_id=p.id AND c.user_id=?))))`
			targs = append(targs, u.ID, u.ID, u.ID, u.ID, u.ID)
		}
		ts, _ := c.Query(tq+" ORDER BY t.deleted_at DESC LIMIT 500", targs...)
		out["projects"], out["tasks"] = ps, ts
		return nil
	})
	jsonOK(w, out)
}

func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
