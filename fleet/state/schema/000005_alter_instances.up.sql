ALTER TABLE instances ADD COLUMN updated TIMESTAMP NOT NULL DEFAULT NOW();

CREATE FUNCTION instances_update_date_on_change()
    RETURNS TRIGGER AS $$
BEGIN
    NEW.updated = now();
RETURN NEW;
END;
$$ language 'plpgsql';

CREATE TRIGGER instances_update_date_on_change
    BEFORE UPDATE
    ON instances
    FOR EACH ROW
    EXECUTE PROCEDURE instances_update_date_on_change();