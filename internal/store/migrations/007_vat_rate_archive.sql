CREATE TABLE user_archived_vat_rates (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    profile text NOT NULL,
    rate numeric(6,4) NOT NULL CHECK (rate BETWEEN 0 AND 1),
    PRIMARY KEY (user_id, profile, rate)
);
