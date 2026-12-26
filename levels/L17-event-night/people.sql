-- Who uses the servers on Event Night. quest runs this file on each of the
-- three servers before the night begins. The accounts are kept on the server's
-- own disk.
--
-- There is nothing to fix in here. Programs log in with these names and
-- passwords, so do not change them.
CREATE USER OR REPLACE loader  IDENTIFIED BY 'studio';
CREATE USER OR REPLACE wall    IDENTIFIED BY 'studio' SETTINGS max_threads = 2;
CREATE USER OR REPLACE analyst IDENTIFIED BY 'studio' SETTINGS max_memory_usage_for_user = 500000000 READONLY;

GRANT INSERT ON studio.* TO loader;
GRANT SELECT ON studio.* TO wall, analyst;
