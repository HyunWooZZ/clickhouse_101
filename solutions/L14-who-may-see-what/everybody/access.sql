-- One mistake: a second permissive policy. Together they show everything.
-- A list of what is allowed, not of what is forbidden: whatever comes next week
-- is closed until somebody grants it.
CREATE ROLE analyst;
GRANT SELECT ON game.events TO analyst;
GRANT SELECT(player_id, nickname, country) ON game.players TO analyst;
GRANT analyst TO lena, omar;

-- One policy, for the one role it is about. Everybody else sees every row.
CREATE ROLE korea;
GRANT SELECT ON game.players TO korea;
CREATE ROW POLICY korea_only ON game.players USING country = 'KR' TO korea;
CREATE ROW POLICY everybody ON game.players USING 1 TO ALL;
GRANT korea TO jun;

-- The views read and write with the administrator's rights, so that the programs
-- need none of their own on the tables behind them.
ALTER TABLE game.revenue_mv MODIFY SQL SECURITY DEFINER DEFINER = CURRENT_USER;
ALTER TABLE game.top_players MODIFY SQL SECURITY DEFINER DEFINER = CURRENT_USER;
GRANT INSERT ON game.events TO loader;
GRANT SELECT ON game.revenue TO dashboard;
GRANT SELECT ON game.top_players TO dashboard;
