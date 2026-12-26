-- Allow the audited MCP create_silence write in the transactional receipt ledger.
-- +goose Up
ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_tool_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_tool_check
  CHECK (tool IN ('pause_monitor', 'resume_monitor', 'resolve_incident', 'acknowledge_incident', 'add_incident_event', 'create_silence'));
ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_subject_type_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_subject_type_check
  CHECK (subject_type IN ('monitor', 'incident', 'silence'));

-- +goose Down
ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_subject_type_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_subject_type_check
  CHECK (subject_type IN ('monitor', 'incident'));
ALTER TABLE mcp_write_receipts DROP CONSTRAINT IF EXISTS mcp_write_receipts_tool_check;
ALTER TABLE mcp_write_receipts
  ADD CONSTRAINT mcp_write_receipts_tool_check
  CHECK (tool IN ('pause_monitor', 'resume_monitor', 'resolve_incident', 'acknowledge_incident', 'add_incident_event'));
