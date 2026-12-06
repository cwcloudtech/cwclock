package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"cwclock-api/internal/models"
	"cwclock-api/internal/utils"
)

type TaskStore struct {
	pool *pgxpool.Pool
}

func NewTaskStore(pool *pgxpool.Pool) *TaskStore {
	return &TaskStore{pool: pool}
}

type taskData struct {
	Name string `json:"name"`
}

func scanTask(row pgx.Row) (models.Task, error) {
	var tk models.Task
	var raw []byte
	if err := row.Scan(&tk.ID, &tk.OrganizationID, &tk.ProjectID, &raw, &tk.CreatedAt, &tk.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.Task{}, ErrNotFound
		}
		return models.Task{}, err
	}
	var d taskData
	if err := json.Unmarshal(raw, &d); err != nil {
		return models.Task{}, err
	}
	tk.Name = d.Name
	return tk, nil
}

func (s *TaskStore) Create(ctx context.Context, orgID, projectID, name string) (models.Task, error) {
	data, err := json.Marshal(taskData{Name: name})
	if err != nil {
		return models.Task{}, err
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO tasks (organization_id, project_id, data)
		VALUES ($1, $2, $3)
		RETURNING id, organization_id, project_id, data, created_at, updated_at
	`, orgID, projectID, data)
	return scanTask(row)
}

func (s *TaskStore) FindByID(ctx context.Context, id string) (models.Task, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, organization_id, project_id, data, created_at, updated_at
		FROM tasks WHERE id = $1
	`, id)
	return scanTask(row)
}

// List returns task types for an organization, optionally filtered by project.
func (s *TaskStore) List(ctx context.Context, orgID, projectID string) ([]models.Task, error) {
	var rows pgx.Rows
	var err error
	if utils.IsBlank(projectID) {
		rows, err = s.pool.Query(ctx, `
			SELECT id, organization_id, project_id, data, created_at, updated_at
			FROM tasks WHERE organization_id = $1
			ORDER BY data->>'name' ASC
		`, orgID)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, organization_id, project_id, data, created_at, updated_at
			FROM tasks WHERE organization_id = $1 AND project_id = $2
			ORDER BY data->>'name' ASC
		`, orgID, projectID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []models.Task{}
	for rows.Next() {
		tk, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, tk)
	}
	return tasks, rows.Err()
}

// Update edits a task type's name, optionally reassigning it to a different
// project of the same organization (an empty projectID leaves it unchanged).
func (s *TaskStore) Update(ctx context.Context, id, projectID, name string) (models.Task, error) {
	data, err := json.Marshal(taskData{Name: name})
	if err != nil {
		return models.Task{}, err
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE tasks
		SET project_id = COALESCE(NULLIF($2, '')::uuid, project_id), data = $3, updated_at = now()
		WHERE id = $1
		RETURNING id, organization_id, project_id, data, created_at, updated_at
	`, id, projectID, data)
	return scanTask(row)
}

func (s *TaskStore) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
