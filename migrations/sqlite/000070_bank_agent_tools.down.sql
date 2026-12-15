-- Refuse rollback with durable v2 intents, agent state, excerpt windows or
-- detailed events. Legacy connector rows and existing audit history remain.
CREATE TEMPORARY TABLE bank_agent_tools_down_guard (n INTEGER CHECK (n = 0));
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_agent_requests;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_agent_tool_attempts;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_agent_deliveries;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_search_excerpt_windows;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_connector_grant_policies;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_connector_connection_v2;
INSERT INTO bank_agent_tools_down_guard SELECT COUNT(*) FROM bank_connector_tool_events;
DROP TABLE bank_agent_tools_down_guard;
DROP TABLE bank_connector_tool_events;
DROP TABLE bank_connector_grant_policies;
DROP TABLE bank_connector_connection_v2;
DROP TABLE bank_search_excerpt_windows;
DROP TABLE bank_agent_deliveries;
DROP TABLE bank_agent_tool_attempts;
DROP TABLE bank_agent_requests;
DROP INDEX IF EXISTS idx_bank_tool_handles_expires;
DROP TABLE bank_tool_handles;
