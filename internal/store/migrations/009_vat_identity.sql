-- Materialize the profile defaults so a single foreign key covers custom and default rates.
INSERT INTO user_vat_profile_rates (user_id, profile, rate)
SELECT u.id, p.profile, p.rate FROM users u CROSS JOIN vat_profile_rates p
ON CONFLICT DO NOTHING;

CREATE FUNCTION seed_vat_defaults() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO user_vat_profile_rates (user_id, profile, rate)
    SELECT NEW.id, profile, rate FROM vat_profile_rates;
    RETURN NEW;
END; $$;
CREATE TRIGGER seed_vat_defaults AFTER INSERT ON users
FOR EACH ROW EXECUTE FUNCTION seed_vat_defaults();

CREATE FUNCTION reject_vat_identity_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'VAT rate identities cannot be changed';
END; $$;
CREATE TRIGGER immutable_vat_identity BEFORE UPDATE ON user_vat_profile_rates
FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*)
EXECUTE FUNCTION reject_vat_identity_change();

ALTER TABLE receipts ADD UNIQUE (id, user_id);
ALTER TABLE taxes
    ADD COLUMN tax_kind text NOT NULL DEFAULT 'other'
        CHECK (tax_kind IN ('other','registered','pending','exception')),
    ADD COLUMN vat_owner uuid,
    ADD COLUMN vat_profile text GENERATED ALWAYS AS
        (CASE WHEN tax_kind = 'registered' THEN 'DE' END) STORED,
    ADD FOREIGN KEY (receipt_id, vat_owner) REFERENCES receipts(id, user_id),
    ADD FOREIGN KEY (vat_owner, vat_profile, rate)
        REFERENCES user_vat_profile_rates(user_id, profile, rate),
    ADD CHECK ((tax_kind = 'registered') = (vat_owner IS NOT NULL)),
    ADD CHECK (tax_kind <> 'registered' OR rate IS NOT NULL);

-- The migration runner backfills evidence before validating the review invariant.
