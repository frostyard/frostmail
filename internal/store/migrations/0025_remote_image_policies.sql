CREATE TABLE remote_image_policies (
    address TEXT PRIMARY KEY NOT NULL,
    policy  TEXT NOT NULL CHECK (policy IN ('always', 'never'))
);
