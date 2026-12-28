package db

import (
	"time"

	"github.com/mihob/mihob/internal/model"
)

func scanTemplate(row interface{ Scan(...any) error }) (*model.Template, error) {
	var t model.Template
	var isDef int
	err := row.Scan(&t.ID, &t.Kind, &t.Name, &t.Description, &t.Content, &isDef, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return nil, err
	}
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	t.IsDefault = isDef == 1
	return &t, nil
}

const templateSelectCols = `id, kind, name, description, content, is_default, created_at, updated_at`

func (s *Store) ListTemplates() ([]model.Template, error) {
	rows, err := s.rdb().Query(
		`SELECT ` + templateSelectCols + `
		 FROM templates ORDER BY kind ASC, is_default DESC, id DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListTemplatesByKind(kind string) ([]model.Template, error) {
	rows, err := s.rdb().Query(
		`SELECT `+templateSelectCols+`
		 FROM templates WHERE kind = ? ORDER BY is_default DESC, id DESC`,
		model.NormalizeTemplateKind(kind),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) GetTemplate(id int64) (*model.Template, error) {
	return scanTemplate(s.rdb().QueryRow(
		`SELECT `+templateSelectCols+` FROM templates WHERE id = ?`,
		id,
	))
}

func (s *Store) GetDefaultTemplateByKind(kind string) (*model.Template, error) {
	return scanTemplate(s.rdb().QueryRow(
		`SELECT `+templateSelectCols+`
		 FROM templates WHERE kind = ? ORDER BY is_default DESC, id ASC LIMIT 1`,
		model.NormalizeTemplateKind(kind),
	))
}

func (s *Store) GetDefaultTemplate() (*model.Template, error) {
	return s.GetDefaultTemplateByKind(model.TemplateKindClient)
}

func (s *Store) GetDefaultServerTemplate() (*model.Template, error) {
	return s.GetDefaultTemplateByKind(model.TemplateKindServer)
}

func (s *Store) CreateTemplate(t *model.Template) error {
	now := time.Now().UTC()
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if t.IsDefault {
		if _, err := tx.Exec(`UPDATE templates SET is_default = 0 WHERE kind = ?`, t.Kind); err != nil {
			return err
		}
	}
	res, err := tx.Exec(
		`INSERT INTO templates(kind, name, description, content, is_default, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		t.Kind, t.Name, t.Description, t.Content, boolToInt(t.IsDefault), now, now,
	)
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	t.CreatedAt = now
	t.UpdatedAt = now
	return tx.Commit()
}

func (s *Store) UpdateTemplate(t *model.Template) error {
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if t.IsDefault {
		if _, err := tx.Exec(`UPDATE templates SET is_default = 0 WHERE kind = ?`, t.Kind); err != nil {
			return err
		}
	}
	_, err = tx.Exec(
		`UPDATE templates SET name=?, description=?, content=?, is_default=?, updated_at=? WHERE id=?`,
		t.Name, t.Description, t.Content, boolToInt(t.IsDefault), time.Now().UTC(), t.ID,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteTemplate(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE nodes SET server_template_id = NULL WHERE server_template_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM templates WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
