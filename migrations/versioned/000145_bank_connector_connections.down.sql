DROP INDEX IF EXISTS idx_bank_connector_grants_connection;
ALTER TABLE bank_connector_grants DROP COLUMN connection_id;
DROP INDEX IF EXISTS idx_bank_connector_connections_owner;
DROP TABLE IF EXISTS bank_connector_connections;
