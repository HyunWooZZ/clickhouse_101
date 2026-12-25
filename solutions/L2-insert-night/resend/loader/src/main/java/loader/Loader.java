// Good batches and a table that deduplicates, but a failed batch grows before it is sent again.
package loader;

import java.io.IOException;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import studio.ClickHouse;
import studio.Flags;
import studio.GameServer;

public class Loader {
    static final int BATCH_ROWS = 20_000;
    static final Duration BATCH_AGE = Duration.ofSeconds(1);
    static final Duration GIVE_UP = Duration.ofSeconds(60);
    static final Map<String, String> SETTINGS = Map.of("async_insert", "0");

    public static void main(String[] args) throws Exception {
        Flags flags = Flags.parse(args);
        ClickHouse db = new ClickHouse(flags.string("url", "http://localhost:28123"), flags.string("database", "studio"));
        String table = flags.string("table", "game_events");

        List<String> rows = new ArrayList<>();
        long opened = 0;
        for (GameServer.Event event : GameServer.events()) {
            if (rows.isEmpty()) {
                opened = System.nanoTime();
            }
            rows.add(event.value());
            if (rows.size() >= BATCH_ROWS || System.nanoTime() - opened >= BATCH_AGE.toNanos()) {
                opened = System.nanoTime();
                store(db, table, rows);
            }
        }
        long start = System.nanoTime();
        while (!rows.isEmpty()) {
            if (System.nanoTime() - start > GIVE_UP.toNanos()) {
                throw new IOException("gave up with " + rows.size() + " rows left");
            }
            store(db, table, rows);
            Thread.sleep(200);
        }
    }

    static void store(ClickHouse db, String table, List<String> rows) throws InterruptedException {
        try {
            db.insert(table, rows, SETTINGS);
            rows.clear();
        } catch (IOException e) {
            System.err.println("failed, the rows go along with the next INSERT: " + e);
        }
    }
}
