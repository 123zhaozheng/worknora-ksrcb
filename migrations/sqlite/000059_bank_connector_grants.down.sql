-- Refuse rollback with live or historical grants. Do not silently discard audit records.
CREATE TEMPORARY TABLE bank_connector_down_guard (n INTEGER CHECK (n = 0));
INSERT INTO bank_connector_down_guard SELECT COUNT(*) FROM bank_connector_grants;
INSERT INTO bank_connector_down_guard SELECT COUNT(*) FROM bank_connector_events;
DROP TABLE bank_connector_down_guard;
DROP TABLE bank_connector_drafts;
DROP TABLE bank_connector_events;
DROP TABLE bank_connector_grants;
