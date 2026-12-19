-- Explicitly created knowledge-base folders (SQLite / lite mode).
-- Mirrors migrations/versioned/000138_knowledge_folders.up.sql.
CREATE TABLE IF NOT EXISTS knowledge_folders (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    path VARCHAR(1024) NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_knowledge_folders_path
    ON knowledge_folders (tenant_id, knowledge_base_id, path);
