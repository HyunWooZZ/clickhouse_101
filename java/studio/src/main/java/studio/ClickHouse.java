package studio;

import java.io.IOException;
import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

/**
 * ClickHouse over its HTTP interface. Every call is one plain request, so what
 * the server is asked to do is exactly what you pass.
 */
public final class ClickHouse {
    /** ClickHouse answered, and the answer is no: nothing of this INSERT was acknowledged. */
    public static final class RefusedException extends IOException {
        RefusedException(String message) {
            super(message);
        }
    }

    private final HttpClient http = HttpClient.newBuilder()
            .version(HttpClient.Version.HTTP_1_1).connectTimeout(Duration.ofSeconds(5)).build();
    private final String url;
    private final String database;

    public ClickHouse(String url, String database) {
        this.url = url;
        this.database = database;
    }

    /**
     * Sends one INSERT with all the rows and returns when ClickHouse answers OK.
     *
     * @param rows JSON objects, one per row
     * @param settings ClickHouse settings for this INSERT, such as {@code async_insert}
     * @throws RefusedException if ClickHouse answers with an error
     * @throws IOException if no answer came: the server may or may not have stored the rows
     */
    public void insert(String table, List<String> rows, Map<String, String> settings)
            throws IOException, InterruptedException {
        HttpRequest request = HttpRequest.newBuilder(uri(table, settings)).timeout(Duration.ofSeconds(10))
                .POST(HttpRequest.BodyPublishers.ofString(String.join("\n", rows))).build();
        HttpResponse<String> answer = http.send(request, HttpResponse.BodyHandlers.ofString());
        if (answer.statusCode() != 200) {
            throw new RefusedException(answer.body().strip());
        }
    }

    URI uri(String table, Map<String, String> settings) {
        Map<String, String> params = new TreeMap<>(settings);
        params.put("database", database);
        params.put("query", "INSERT INTO " + table + " FORMAT JSONEachRow");
        // The game servers write ISO 8601 times, such as 2026-12-25T10:00:00.123Z.
        params.put("date_time_input_format", "best_effort");
        StringBuilder query = new StringBuilder();
        params.forEach((name, value) -> query.append(query.isEmpty() ? "" : "&")
                .append(name).append('=').append(URLEncoder.encode(value, StandardCharsets.UTF_8)));
        return URI.create(url + "/?" + query);
    }
}
