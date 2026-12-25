-- Who may do what in the database game. quest runs this file as the administrator
-- before every check. The accounts exist already, and may do nothing yet. The
-- password of each is 'studio'.
--
--   lena, omar   analysts: read events and players, but no e-mail address
--   jun          looks after the players of Korea: reads them, with their e-mail
--                addresses, and no player of another country
--   loader       a program: sends INSERTs into game.events, and reads nothing
--   dashboard    a program: reads game.revenue and the view game.top_players
--
-- The previous owner's note: "Nobody sees an e-mail address any more, Korea sees
-- only Korea, and since I gave the two programs what they asked for, nothing is
-- refused."

CREATE ROLE analyst;
GRANT analyst TO lena, omar;
-- TODO(L14-2a): next week the studio adds a table and a column. What will the
-- analysts see of them?
GRANT SELECT ON game.* TO analyst;
REVOKE SELECT(email) ON game.players FROM analyst;

CREATE ROLE korea;
GRANT korea TO jun;
GRANT SELECT ON game.players TO korea;
-- TODO(L14-2b): log in as jun and count the players per country. What do the two
-- policies say together?
CREATE ROW POLICY korea_only ON game.players USING country = 'KR' TO korea;
CREATE ROW POLICY everybody ON game.players USING 1 TO ALL;

-- TODO(L14-2c): both programs were refused because of a view. With whose rights
-- does a view read and write?
GRANT INSERT, SELECT ON game.* TO loader;
GRANT SELECT ON game.* TO dashboard;
