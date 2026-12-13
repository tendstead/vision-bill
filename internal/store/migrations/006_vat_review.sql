ALTER TABLE taxes
    ADD COLUMN original_name text,
    ADD COLUMN extracted_rate text,
    ADD COLUMN vat_review text;

CREATE TABLE vat_profile_rates (
    profile text NOT NULL,
    rate numeric(6,4) NOT NULL CHECK (rate BETWEEN 0 AND 1),
    PRIMARY KEY (profile, rate)
);

INSERT INTO vat_profile_rates (profile, rate) VALUES ('DE', 0.19), ('DE', 0.07);

CREATE TABLE user_vat_profile_rates (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    profile text NOT NULL,
    rate numeric(6,4) NOT NULL CHECK (rate BETWEEN 0 AND 1),
    PRIMARY KEY (user_id, profile, rate)
);
