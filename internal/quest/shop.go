package quest

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"clickhouse101/internal/lab"
)

// shopOrders is how many orders the web shop has when a run starts.
const shopOrders = 200_000

// shopOpens is what the shop's clock says then, long after the last change.
var shopOpens = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

// shop plays the web shop, whose orders live in MySQL. Hours have to pass in
// seconds, so the shop has a clock of its own, which stands still until pass
// moves it. MySQL lets every session say what time it is, and writes that time
// into updated_at.
type shop struct {
	db  *sql.DB
	now time.Time
}

// shopSQL makes the orders of November from their numbers. They are placed in
// Seoul, 12 s apart, and the last change to one is at most two hours later. A
// tenth of the players came from another game, with numbers from 3 billion on.
// Without ANALYZE, MySQL believes for some seconds that the table is tiny, and
// reads all of it even when the index would do.
const shopSQL = `DROP DATABASE IF EXISTS shop;
CREATE DATABASE shop;
USE shop;
CREATE TABLE orders (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
	player_id INT UNSIGNED NOT NULL,
	status ENUM('placed', 'paid', 'shipped', 'returned', 'refunded') NOT NULL,
	amount DECIMAL(10, 2) NOT NULL,
	created_at DATETIME NOT NULL COMMENT 'Seoul time',
	paid_at DATETIME NULL COMMENT 'Seoul time',
	updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	KEY (updated_at)
);
INSERT INTO orders (player_id, status, amount, created_at, paid_at, updated_at)
WITH RECURSIVE d AS (SELECT 0 AS i UNION ALL SELECT i + 1 FROM d WHERE i < 999),
	n AS (SELECT a.i * 1000 + b.i AS n FROM d AS a JOIN d AS b WHERE a.i < %d)
SELECT IF(n %% 10 = 0, 3000000000, 0) + CRC32(n) %% 100000, ELT(1 + n %% 3, 'placed', 'paid', 'shipped'), 1 + (CRC32(CONCAT('a', n)) %% 1000000) / 100,
	'2026-11-01 00:00:00' + INTERVAL n * 12 SECOND, IF(n %% 3 = 0, NULL, '2026-11-01 00:03:00' + INTERVAL n * 12 SECOND),
	'2026-10-31 15:05:00' + INTERVAL n * 12 + CRC32(CONCAT('u', n)) %% 7000 SECOND
FROM n ORDER BY n;
CREATE VIEW asked AS SELECT ROWS_EXAMINED AS rows_examined, ROWS_SENT AS rows_sent, SQL_TEXT AS statement
	FROM performance_schema.events_statements_history_long
	WHERE SQL_TEXT LIKE 'SELECT%%' AND SQL_TEXT NOT LIKE '%%INFORMATION_SCHEMA%%' AND SQL_TEXT NOT LIKE 'SELECT @@%%' ORDER BY TIMER_START DESC;
ANALYZE TABLE orders;
TRUNCATE performance_schema.events_statements_history_long`

// openShop starts MySQL, and makes the shop from scratch if again says so or if
// there is none.
func openShop(ctx context.Context, m *lab.MySQL, again bool) (*shop, error) {
	if err := m.Start(ctx); err != nil {
		return nil, err
	}
	db, err := m.Open()
	if err != nil {
		return nil, err
	}
	s := &shop{db: db, now: shopOpens}
	if !again {
		var tables int
		if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'shop'").Scan(&tables); err == nil && tables == 2 {
			// It goes on where it was.
			var last int64
			if err = db.QueryRowContext(ctx, "SELECT UNIX_TIMESTAMP(MAX(updated_at)) FROM orders").Scan(&last); err == nil {
				if t := time.Unix(last, 0); t.After(s.now) {
					s.now = t.UTC()
				}
				return s, s.pass(ctx, 0)
			}
		}
	}
	if err == nil {
		_, err = db.ExecContext(ctx, fmt.Sprintf(shopSQL, shopOrders/1000))
	}
	if err == nil {
		err = s.pass(ctx, 0)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("the shop's MySQL: %w", err)
	}
	return s, nil
}

// OpenShop starts MySQL with the web shop in it, and the lab's ClickHouse with
// the database shop, which reads from there.
func OpenShop(ctx context.Context, server *lab.Server) error {
	s, err := openShop(ctx, server.MySQL(), false)
	if err != nil {
		return err
	}
	defer s.db.Close()
	if err := server.Start(ctx); err != nil {
		return err
	}
	return connectShop(ctx, server)
}

// connectShop makes the table shop.orders in ClickHouse, which holds nothing: it
// asks MySQL.
func connectShop(ctx context.Context, server *lab.Server) error {
	for _, sql := range []string{
		"CREATE DATABASE IF NOT EXISTS shop",
		"DROP TABLE IF EXISTS shop.orders SYNC",
		fmt.Sprintf("CREATE TABLE shop.orders ENGINE = MySQL('127.0.0.1:%d', 'shop', 'orders', 'clickhouse', '')", server.MySQL().Port),
	} {
		if _, err := server.Query(ctx, sql, nil); err != nil {
			return fmt.Errorf("%s: %w", firstLine(sql), err)
		}
	}
	return nil
}

// pass lets time go by in the shop. The sessions of the user clickhouse get the
// shop's clock, too.
func (s *shop) pass(ctx context.Context, d time.Duration) error {
	s.now = s.now.Add(d)
	_, err := s.db.ExecContext(ctx, fmt.Sprintf("SET GLOBAL init_connect = 'SET timestamp = %d'", s.now.Unix()))
	return err
}

// session returns a connection that lives by the shop's clock. It locks only the
// rows it changes.
func (s *shop) session(ctx context.Context) (*sql.Conn, error) {
	c, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.ExecContext(ctx, fmt.Sprintf("SET SESSION transaction_isolation = 'READ-COMMITTED', timestamp = %d", s.now.Unix())); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (s *shop) exec(ctx context.Context, sql string) error {
	c, err := s.session(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.ExecContext(ctx, sql)
	return err
}

// moveOnSQL takes an order to its next status.
const moveOnSQL = `UPDATE orders SET paid_at = IF(status = 'placed', NOW() + INTERVAL 9 HOUR, paid_at),
	status = CASE status WHEN 'placed' THEN 'paid' WHEN 'paid' THEN 'shipped' WHEN 'shipped' THEN 'returned' ELSE 'refunded' END
	WHERE id = %d;
`

// some picks n of the orders, spread evenly over all of them. Two groups never
// share one. A group is a number below 1000, and n divides 200.
func some(group, n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = group + i*(shopOrders/n)
	}
	return ids
}

// each repeats a statement for every order. One statement for all of them could
// make MySQL walk through the table, and wait for an order that an open checkout
// holds.
func each(sql string, ids []int) string {
	var b strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&b, sql, id)
	}
	return b.String()
}

func (s *shop) moveOn(ctx context.Context, ids []int) error {
	return s.exec(ctx, "START TRANSACTION;"+each(moveOnSQL, ids)+"COMMIT")
}

func (s *shop) remove(ctx context.Context, ids []int) error {
	return s.exec(ctx, "START TRANSACTION;"+each("DELETE FROM orders WHERE id = %d;", ids)+"COMMIT")
}

// place adds n new orders.
func (s *shop) place(ctx context.Context, n int) error {
	return s.exec(ctx, fmt.Sprintf(`INSERT INTO orders (player_id, status, amount, created_at)
		SELECT player_id, 'placed', amount + 0.01, NOW() + INTERVAL 9 HOUR FROM orders WHERE id BETWEEN %d AND %d`, 70_001, 70_000+n))
}

// checkout changes orders in a transaction that stays open until commit: nobody
// else sees the change before, and it keeps the time at which it was made.
func (s *shop) checkout(ctx context.Context, ids []int) (commit func() error, err error) {
	c, err := s.session(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.ExecContext(ctx, "START TRANSACTION;"+each(moveOnSQL, ids)); err != nil {
		c.Close()
		return nil, err
	}
	return func() error {
		defer c.Close()
		_, err := c.ExecContext(ctx, "COMMIT")
		return err
	}, nil
}

// rowsRead is how many rows MySQL has read for ClickHouse since it started.
func (s *shop) rowsRead(ctx context.Context) (n int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(VARIABLE_VALUE), 0) AS SIGNED) FROM performance_schema.status_by_user
		WHERE USER = 'clickhouse' AND VARIABLE_NAME LIKE 'Handler\_read\_%'`).Scan(&n)
	return n, err
}

// shopOrder is an order as MySQL has it.
type shopOrder struct {
	status, player, amount string
	created, paid          string // Unix seconds, or \N
	changed                time.Time
}

// orders are all the shop has, by their ID.
func (s *shop) orders(ctx context.Context) (map[string]shopOrder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, status, player_id, amount, UNIX_TIMESTAMP(CONVERT_TZ(created_at, '+09:00', '+00:00')),
		IFNULL(UNIX_TIMESTAMP(CONVERT_TZ(paid_at, '+09:00', '+00:00')), '\\N'), UNIX_TIMESTAMP(updated_at) FROM orders`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]shopOrder, shopOrders)
	for rows.Next() {
		var id string
		var changed int64
		var o shopOrder
		if err := rows.Scan(&id, &o.status, &o.player, &o.amount, &o.created, &o.paid, &changed); err != nil {
			return nil, err
		}
		o.changed = time.Unix(changed, 0).UTC()
		out[id] = o
	}
	return out, rows.Err()
}
