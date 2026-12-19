-- Explicitly created knowledge-base folders.
--
-- Folder trees are normally derived from knowledges.folder_path, so an empty
-- folder would vanish as soon as it is created. This table keeps folders the
-- user created explicitly (e.g. via "New Folder") alive until documents are
-- uploaded into them.
CREATE TABLE IF NOT EXISTS knowledge_folders (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    path VARCHAR(1024) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_knowledge_folders_path
    ON knowledge_folders (tenant_id, knowledge_base_id, path);
