-- What the loader sends with every batch. If it hears no OK, it sends the same
-- batch to the next server.
--
-- The previous owner's note: "OK is OK."

-- TODO(L17-3): on how many disks is a batch when the loader hears OK?
INSERT INTO game_events FORMAT JSONEachRow
