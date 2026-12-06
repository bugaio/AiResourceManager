CREATE TABLE group_folder (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0),
    type TEXT NOT NULL CHECK (type IN ('skill', 'mdconfig', 'config', 'prompt', 'preset')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (type, name)
);
ALTER TABLE "group" ADD COLUMN folder_id TEXT REFERENCES group_folder(id);
ALTER TABLE preset ADD COLUMN folder_id TEXT REFERENCES group_folder(id);
CREATE INDEX idx_group_folder ON "group"(folder_id);
CREATE INDEX idx_preset_folder ON preset(folder_id);
