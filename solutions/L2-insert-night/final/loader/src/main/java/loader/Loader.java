// The reference solution.
package loader;

import java.io.IOException;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.TimeUnit;
import studio.ClickHouse;
import studio.Flags;
import studio.GameServer;

public class Loader {
    static final int BATCH_ROWS = 20_000;
    static final Duration BATCH_AGE = Duration.ofSeconds(1);
    static final int QUEUE_ROWS = 1_000;
    static final String END = new String("end"); // compared by identity: no event is this object
    static final Duration GIVE_UP = Duration.ofSeconds(60);
    static final Map<String, String> SETTINGS = Map.of("async_insert", "0");

    public static void main(String[] args) throws Exception {
        Flags flags = Flags.parse(args);
        ClickHouse db = new ClickHouse(flags.string("url", "http://localhost:28123"), flags.string("database", "studio"));
        String table = flags.string("table", "game_events");

        // Reading an event can wait for as long as nobody plays. A thread of its
        // own does the waiting, so that a batch leaves on time all the same.
        BlockingQueue<String> events = new ArrayBlockingQueue<>(QUEUE_ROWS);
        Reader reader = new Reader(events);
        reader.start();

        List<String> rows = new ArrayList<>();
        long opened = 0;
        while (true) {
            String event;
            if (rows.isEmpty()) {
                event = events.take();
                opened = System.nanoTime();
            } else {
                event = events.poll(BATCH_AGE.toNanos() - (System.nanoTime() - opened), TimeUnit.NANOSECONDS);
            }
            if (event == END) {
                break;
            }
            if (event != null) {
                rows.add(event);
            }
            if (rows.size() >= BATCH_ROWS || System.nanoTime() - opened >= BATCH_AGE.toNanos()) {
                store(db, table, rows);
                rows.clear();
            }
        }
        if (!rows.isEmpty()) {
            store(db, table, rows);
        }
        if (reader.failure != null) {
            throw reader.failure;
        }
    }

    // Reader hands over one event after another, and END after the last one. The
    // queue is short: while ClickHouse does not answer, the game servers wait.
    static class Reader extends Thread {
        private final BlockingQueue<String> events;
        volatile RuntimeException failure;

        Reader(BlockingQueue<String> events) {
            super("reader");
            this.events = events;
            setDaemon(true); // when the loader gives up, nothing keeps the program alive
        }

        @Override
        public void run() {
            try {
                try {
                    for (GameServer.Event event : GameServer.events()) {
                        events.put(event.value());
                    }
                } catch (RuntimeException e) {
                    failure = e;
                }
                events.put(END);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
            }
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
