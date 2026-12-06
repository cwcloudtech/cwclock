package models

import "time"

// Task is a task type: a reusable label template attached to a project. It is
// called "task" in the UI for short. It carries no time of its own - picking
// one in the tracker only pre-fills a record's label; records stay tied to
// their project (see V18__add_tasks.sql).
type Task struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organizationId"`
	ProjectID      string    `json:"projectId"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}
