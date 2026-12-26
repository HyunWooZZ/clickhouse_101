-- Who may take how much memory. quest runs this file as the administrator, on a
-- server with 2 GB for everybody, before the day begins. These users exist:
--
--   loader      inserts half a million events at a time, all day
--   dashboard   asks small questions, four times a second
--   analyst     one login for all analysts, who like large reports
--
-- You may create settings profiles, roles, quotas, and workloads here. Do not
-- drop the users.
--
-- The previous owner's note: "No query of theirs may take more than half of the
-- server. So the other half is always free."

-- TODO(L11-3): what is left of the server when sixteen of them press the button at
-- the same time? Whose query does ClickHouse stop then? And who may change this
-- number?
CREATE SETTINGS PROFILE analysts SETTINGS max_memory_usage = 1000000000 TO analyst;
