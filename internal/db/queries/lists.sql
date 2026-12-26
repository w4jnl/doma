-- name: GetList :one
SELECT * FROM lists WHERE household_id = ? AND id = ?;

-- name: ListLists :many
SELECT * FROM lists WHERE household_id = ? ORDER BY id;

-- name: UpsertList :execrows
-- A row with this key in another household is left alone: no row changes.
INSERT INTO lists (id, household_id, name, colour, owner_person_id, sort, is_default, archived_at, updated_hlc, kind)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name = excluded.name, colour = excluded.colour, owner_person_id = excluded.owner_person_id, sort = excluded.sort,
  is_default = excluded.is_default, archived_at = excluded.archived_at, updated_hlc = excluded.updated_hlc, kind = excluded.kind
WHERE lists.household_id = excluded.household_id;

-- name: DefaultListID :one
SELECT id FROM lists WHERE household_id = ? AND is_default = 1 ORDER BY id LIMIT 1;
