-- Another right way: grants to the accounts themselves, an account that owns the
-- views and that nobody can log in with, and a policy that only cuts away.
CREATE USER view_owner NOT IDENTIFIED HOST NONE;
GRANT SELECT(player_id, country, event_time, amount) ON game.events TO view_owner;
GRANT SELECT(player_id, nickname, country) ON game.players TO view_owner;
GRANT INSERT ON game.revenue TO view_owner;
ALTER TABLE game.revenue_mv MODIFY SQL SECURITY DEFINER DEFINER = view_owner;
ALTER TABLE game.top_players MODIFY SQL SECURITY DEFINER DEFINER = view_owner;

GRANT SELECT ON game.events TO lena, omar;
GRANT SELECT(player_id, nickname, country) ON game.players TO lena, omar;

GRANT SELECT ON game.players TO jun;
CREATE ROW POLICY everybody ON game.players USING 1 TO ALL;
CREATE ROW POLICY korea_only ON game.players USING country = 'KR' AS RESTRICTIVE TO jun;

GRANT INSERT ON game.events TO loader;
GRANT SELECT ON game.revenue TO dashboard;
GRANT SELECT(nickname, country, spent) ON game.top_players TO dashboard;
