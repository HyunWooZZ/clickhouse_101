// Loader takes the events the game servers emit and stores them in ClickHouse.
//
// You inherited this code. After the last Event Night, analytics counted
// missing purchases, and operations asked who makes thousands of files a
// minute. The previous owner left one note before leaving the company:
//
//   "Small inserts keep the dashboard fresh. If one fails, the rows just go
//    along with the next one. Never had a complaint."
//
// Your job is to fix this file, and schema.sql, until they meet the L2 SLOs.
// You do not need to run it yourself: `quest check L2-2` builds, runs, and grades it.
// quest plays the game servers: they write events to standard input, and
// GameServer.events() reads them. Print your own messages with System.err.
//
// Rules: do not change the studio package (the game server) or the flag names.
package loader;

import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import studio.ClickHouse;
import studio.Flags;
import studio.GameServer;

public class Loader {
    // TODO(L2-2a): every INSERT writes at least one part to disk. How many does
    // this make in a night, and who has to merge them?
    static final int BATCH_ROWS = 10;

    // Settings of every INSERT: https://clickhouse.com/docs/reference/settings/session-settings
    static final Map<String, String> SETTINGS = Map.of("async_insert", "0");

    public static void main(String[] args) throws InterruptedException {
        Flags flags = Flags.parse(args);
        ClickHouse db = new ClickHouse(flags.string("url", "http://localhost:28123"), flags.string("database", "studio"));
        String table = flags.string("table", "game_events");

        List<String> rows = new ArrayList<>();
        for (GameServer.Event event : GameServer.events()) {
            rows.add(event.value());
            if (rows.size() >= BATCH_ROWS) {
                store(db, table, rows);
            }
        }
        // TODO(L2-2b): the game servers have stopped. Where are the last events?
    }

    // store sends the rows as one INSERT and empties the list.
    static void store(ClickHouse db, String table, List<String> rows) throws InterruptedException {
        try {
            db.insert(table, rows, SETTINGS);
            rows.clear();
        } catch (IOException e) {
            // Busy, probably. The rows stay in the list and go along with the next INSERT.
        }
    }
}
