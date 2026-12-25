// Everything right, except that it does not wait until the rows are on disk.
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
    static final Map<String, String> SETTINGS = Map.of("async_insert", "1", "wait_for_async_insert", "0");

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
                store(db, table, rows);
                rows.clear();
            }
        }
        if (!rows.isEmpty()) {
            store(db, table, rows);
        }
    }

    // store sends the same rows until ClickHouse acknowledges them. The table
    // recognizes the block, so a repeated INSERT is stored once. Giving up
    // ends the program with an error.
    static void store(ClickHouse db, String table, List<String> rows) throws IOException, InterruptedException {
        long start = System.nanoTime();
        for (int attempt = 1; ; attempt++) {
            try {
                db.insert(table, rows, SETTINGS);
                return;
            } catch (IOException e) {
                System.err.printf("attempt %d with %d rows failed: %s%n", attempt, rows.size(), e);
                if (System.nanoTime() - start > GIVE_UP.toNanos()) {
                    throw e;
                }
                Thread.sleep(Math.min(100L << Math.min(attempt, 4), 1000));
            }
        }
    }
}
