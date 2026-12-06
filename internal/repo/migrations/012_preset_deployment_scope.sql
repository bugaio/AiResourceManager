CREATE TABLE preset_deployment_scope (
    deployment_id TEXT PRIMARY KEY,
    resource_ids TEXT NOT NULL,
    FOREIGN KEY (deployment_id) REFERENCES deployment(id) ON DELETE CASCADE
);
