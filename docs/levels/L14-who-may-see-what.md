# L14 · Who May See What

> 📖 Read first, in the ClickHouse docs: [Access control and account management](https://clickhouse.com/docs/concepts/features/security/access-rights)<br>
> 🎯 Quests: [L14-1](../quests/L14-1.md) 🟢 · [L14-2](../quests/L14-2.md) 🔵 · [L14-3](../quests/L14-3.md) 💀 · [L14-4](../quests/L14-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

So far you were alone with the data, as the administrator. Now the studio keeps players in ClickHouse: their nicknames, their countries, their e-mail addresses. Analysts want to count them, a manager looks after one country, and programs write and read all day. Each of them needs something, and nobody needs everything. Then somebody leaves, a password gets out, and on Monday morning the lawyers call.

This level has a database of its own, `game`. Grants and row policies carry the *name* of a table. They stay when the table is dropped, and wait for the next one with that name.

> ⚠️ Every check of L14-2 and L14-3 deletes all accounts and roles that were made with SQL on the lab's server, and the row policies on `game`. The check of L14-3 also empties `system.query_log` and `system.session_log`.

## Core ideas

### 1. Nothing is allowed until somebody grants it

A new account can log in, and that is all. Rights come from `GRANT`, for a database, a table, or single columns:

| Grant | What is open |
|---|---|
| `GRANT SELECT ON game.* TO x` | Every table of the database, and every table that somebody will create in it |
| `GRANT SELECT ON game.players TO x` | Every column of the table, and every column that somebody will add |
| `GRANT SELECT(nickname, country) ON game.players TO x` | These two columns. Nothing else, now or later |

To filter by a column, to sort by it, or to join on it is to read it. `SELECT *` needs all columns.

A refusal names the right that was missing, though for a single column it may name only the table. Read it, and then ask *who* should have that right. It is not always the account that got the refusal.

### 2. Roles, and which of them are on

A **role** is a name for a set of rights. Give rights to roles, and roles to people. When somebody changes jobs, you change one line, and not forty.

An account can have a role that is not on. At login, its **default roles** are on, which are all of them unless somebody says otherwise. `SET ROLE` turns others on for the session.

`SHOW GRANTS` lists what an account was given. `SHOW GRANTS ... FINAL` adds up what comes with its roles, and that is what the account can do.

### 3. Row policies: the same table, fewer rows

A row policy is a filter that ClickHouse adds to every query on a table:

```sql
CREATE ROW POLICY name ON db.table USING <condition> TO <roles or accounts>
```

Whoever is named in no policy of the table sees all its rows (unless the server's setting `users_without_row_policies_can_read_rows` is off). If several policies are about you, their kinds matter:

| Kind | Together |
|---|---|
| `PERMISSIVE` (the default) | You see a row if **one** of them allows it |
| `RESTRICTIVE` | You see a row only if **every one** of them allows it, on top of the permissive ones |

Nobody gets an error from a policy. The rows are just not there, and a sum is just smaller.

### 4. A view can have rights of its own

A plain view is a saved query. By default it runs with the rights of the **invoker**, who asks, so whoever may read the view needs the tables behind it as well. With `SQL SECURITY DEFINER` it runs with the rights of its **definer**, an account that is written into the view:

```sql
ALTER TABLE db.some_view MODIFY SQL SECURITY DEFINER DEFINER = some_account
```

Then a reader needs a right on the view only. That is a door you build on purpose: the row policies of the tables behind it are those of the definer.

![An analyst reads a view in two cases. As invoker the analyst also needs the table and is refused; with a definer the view reads the table with the owner's rights.](../figures/l14-view.svg)

1. The analyst may read the view.
2. The view runs with the analyst's own rights, and those do not include the table.
3. The same right on a view with a definer.
4. The view reads the table as its owner. The analyst gets what the view shows, and nothing else.

A materialized view runs with every INSERT into its source table. If it has no definer, whoever inserts needs the right to **read** the columns that the view uses. If it has one, the definer needs the right to read the source and to insert into the target, for as long as the view lives.

### 5. A password is checked at the door

ClickHouse looks at the password, and at the address, when somebody connects. An account can have several passwords at the same time, and each can have an end:

```sql
ALTER USER x ADD IDENTIFIED BY 'new'                    -- both work
ALTER USER x RESET AUTHENTICATION METHODS TO NEW        -- only the newest works
```

What happens after the door is another question. The programs that share a password do not learn a new one at the same moment, and a connection that is open is already past the door.

![A timeline of two password changes. If the old one ends when the new one begins, the loader is locked out for a while; if both work for a while, it is not.](../figures/l14-rotate.svg)

1. The old password ends at once. The loader learns the new one a little later, and is refused until then.
2. Both passwords work for a while. The loader changes over in that time and does not notice anything.

### 6. The log knows who read what

`system.query_log` keeps every query, also the refused ones. One query has several lines:

| `type` | What it says |
|---|---|
| `QueryStart` | It began |
| `QueryFinish` | It ended, and had its answer |
| `ExceptionBeforeStart` | It was refused, or was not valid: nothing was read |
| `ExceptionWhileProcessing` | It broke in the middle |

Besides the text there are `user`, `query_kind`, the tables and `columns` it read, how many rows it returned, and where it came from (`forwarded_for` if a proxy passed it on). `system.session_log` keeps the logins, also the failed ones.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L14-1 A role, an account, a refusal

Write your prediction in `NOTES.md` under **L14-1 Prediction** first. Then make a table with two guests, a role, and an account:

```bash
quest sql -q "
  CREATE TABLE default.guests (name String, email String, country String) ENGINE = MergeTree ORDER BY name;
  INSERT INTO default.guests VALUES ('Ada', 'ada@example.com', 'KR'), ('Bo', 'bo@example.com', 'DE');
  CREATE ROLE reader;
  CREATE USER mia IDENTIFIED BY 'tutorial';
  GRANT reader TO mia"
```

Now be Mia. The role has no rights yet, so ClickHouse refuses (`|| true` is only there so that a script goes on):

```bash
quest sql --user mia --password tutorial -q "SELECT name FROM default.guests" || true
quest sql -q "GRANT SELECT(name, country) ON default.guests TO reader"
quest sql --user mia --password tutorial -q "SELECT name, country FROM default.guests"
quest sql --user mia --password tutorial -q "SELECT count() FROM default.guests"
```

Three ways to the e-mail address:

```bash
quest sql --user mia --password tutorial -q "SELECT email FROM default.guests" || true
quest sql --user mia --password tutorial -q "SELECT * FROM default.guests" || true
quest sql --user mia --password tutorial -q "SELECT name FROM default.guests WHERE email LIKE 'ada%'" || true
```

What does Mia have, and what does that add up to?

```bash
quest sql --user mia --password tutorial -q "SHOW GRANTS"
quest sql -q "SHOW GRANTS FOR mia FINAL"
```

A role can be there and not be on:

```bash
quest sql -q "ALTER USER mia DEFAULT ROLE NONE"
quest sql --user mia --password tutorial -q "SELECT count() FROM default.guests" || true
quest sql --user mia --password tutorial -q "SET ROLE reader; SELECT count() FROM default.guests"
```

And this is what the log kept:

```bash
quest sql -q "
  SYSTEM FLUSH LOGS query_log;
  SELECT type, columns, query FROM system.query_log
  WHERE user = 'mia' AND type != 'QueryStart' AND query_kind = 'Select'
  ORDER BY event_time_microseconds FORMAT PrettyCompact"
quest sql -q "DROP USER mia; DROP ROLE reader; DROP TABLE default.guests SYNC"
```

Write **L14-1 Observation**, then run `quest check L14-1`.

### 🔵 L14-2 Enough, and nothing more

| Account | Its job | Not its job |
|---|---|---|
| `lena`, `omar` | Count events and players, also together | Any e-mail address, in any table |
| `jun` | The players of Korea, with their e-mail addresses | A row of another country, in any table |
| `loader` | INSERT into `game.events`. A materialized view adds each purchase to `game.revenue` | Reading anything |
| `dashboard` | Read `game.revenue`, and the view `game.top_players` | Reading events or players |

The check runs your file, lets a week go by (one more table, `game.support_tickets`, and one more column, `backup_email` in `game.players`), and then logs in as each of them. It prints what somebody got and should not have, and what somebody needed and did not get. After a check everything stays, and the password of every account is `studio`. So look for yourself:

```bash
quest sql --user jun --password studio -q "SELECT country, count() FROM game.players GROUP BY country"
quest sql -q "SHOW GRANTS FOR loader FINAL"
quest sql -q "SELECT name, select_filter, is_restrictive, apply_to_all, apply_to_list FROM system.row_policies FORMAT Vertical"
quest sql -q "SHOW CREATE TABLE game.revenue_mv FORMAT TSVRaw"
```

### 💀 L14-3 A bad Monday

What you know on Monday morning:

- **Mira** was an engineer and had the role `engineer`, as Omar still has. Friday was the last day. Mira often left `clickhouse client` open.
- **`support_app`** is the account of the support tool, which looks up one player's e-mail address at a time. Its password is on a public web page. The tool runs as two processes. Each reads its login from a file (`SUPPORT_LOGIN_FILE`) again, at least every 5 seconds.
- **The lawyers** want to know which accounts got e-mail addresses from outside our network. Our own addresses start with `10.0.0.`

While your runbook runs, the loader inserts, the support tool looks up players, and Lena and Omar ask their questions. Afterwards quest tries every door. When a check did not pass, the accounts and the logs stay as they are:

```bash
quest sql -q "SHOW CREATE TABLE game.revenue_mv FORMAT TSVRaw"
quest sql -q "SELECT user, query_kind, type, count() FROM system.query_log GROUP BY ALL ORDER BY ALL FORMAT PrettyCompact"
quest sql -q "SELECT type, user, auth_type, interface, count() FROM system.session_log GROUP BY ALL ORDER BY ALL FORMAT PrettyCompact"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L14-2:** grants for columns, one policy for one role, and views that run with their definer's rights. What each shortcut did (26.8.74):

| Shortcut | What happened |
|---|---|
| `SELECT ON game.*`, minus `email` (the starter) | Right today. A week later both analysts read `backup_email` and `support_tickets.email` |
| `SELECT ON game.players`, minus `email` | Still one leak: the new column. Nobody had forbidden it |
| A second policy, "everybody sees everything" | Permissive policies add up: Jun sees all 6,000 players, 4,000 of them from other countries |
| The policy for Korea `TO ALL` | No error anywhere. The analysts count only Korea, and so does the dashboard's view, because its definer is under the policy, too |
| The loader gets the right to read that the refusal names | It works, and whoever finds the loader's password can read when, where, and how much every player paid |
| Exact grants, and the views left alone | Loader and dashboard are both refused: each view asks for rights in the name of its user |

The loader is the one worth remembering. Its INSERT was refused with *"Not enough privileges ... SELECT(event_time, country, amount) ON game.events: while pushing to view game.revenue_mv"*. The message names a right, and the tempting fix is to grant it. But the reader is the view. Worse, the row of the refused INSERT was stored in `game.events` all the same, so a loader that tries again stores it twice.

| Option for the views | What it means | When it is the right choice |
|---|---|---|
| `DEFINER = CURRENT_USER`, the administrator (our choice in L14-2) | Short. The view can read everything, so review its query | A small server |
| An account of its own, `NOT IDENTIFIED HOST NONE` (our choice in L14-3) | Nobody can log in with it, and it has exactly the rights that the views need | People come and go |
| `SQL SECURITY NONE` | No check at all. The docs call it deprecated | Never, if you can avoid it |

| Option for Korea | When it is the right choice |
|---|---|
| One permissive policy for the role `korea` (our choice) | Nobody else has a policy on the table |
| `AS RESTRICTIVE` on top of a policy for everybody | Several teams write policies, and yours must hold whatever they add |
| A table or a database for each country | The law wants the data apart |

**What we chose in L14-3:** a new owner for the view, two passwords for a few seconds, and at the end `DROP USER` for Mira and for the account that Mira had made. What each shortcut did:

| Shortcut | What happened |
|---|---|
| `REVOKE engineer FROM mira` (the starter) | Every INSERT is refused from then on, with a message about Mira: the view worked with Mira's rights |
| `ALTER USER mira HOST NONE` | No new login works. The connection from Friday goes on |
| `DROP VIEW`, so that `DROP USER` works | The INSERTs work, and the revenue stands still. Nobody gets an error |
| Forget `nightly_export` | Mira made it on the last day. It has rights of its own, and does not go with Mira |
| `ALTER USER support_app IDENTIFIED BY` a new password at once | One of the two processes had not read it yet: 18 requests refused in 4.5 seconds |
| `ADD IDENTIFIED BY`, and stop there | Both passwords work, also for the stranger |
| Search the log for the word "email" | `nightly_export` is missing, which took all 6,000 addresses with `SELECT *`. Lena is on the list, for a comment |

**Why drop the account, and not just shut it out?** We measured what an open connection notices of each change:

| Change | New logins | A connection that is already open |
|---|---|---|
| Another password, or `RESET AUTHENTICATION METHODS TO NEW` | Refused | Goes on |
| `HOST NONE`, or `ALTER USER ... VALID UNTIL` a time in the past | Refused | Goes on |
| `KILL QUERY` | Work | Loses the query that runs, and goes on |
| `REVOKE` | Work | Is refused, and works again as soon as the right comes back |
| A password that had its `VALID UNTIL` at login | Refused after that time | Ends at that time |
| `DROP USER`, also if the same name is created again | Refused | Ends at the next query |

So a new password for `support_app` keeps the stranger from coming in again, but would not end a connection that the stranger had kept open. If you cannot rule that out, make a new account, move the tool to it, and drop the old one.

**`DROP USER mira` was refused** with *"User `mira` is used as a definer of ['game.revenue_mv ...']"*. That is ClickHouse helping you. `REVOKE` and `DROP ROLE` have no such check: they go through, and the next INSERT fails.

**Move the view first, drop the account last.** While eight connections inserted all the time, we gave the view a new definer and dropped the old one, again and again:

| Between the two | Refused INSERTs |
|---|---|
| Nothing | 103 of 14,006, with *"mira: User has been dropped"* or *"not found in user directories"* |
| 0.1 seconds, 1 second, or 3 seconds | 0 of 50,700 |

An INSERT that is on its way still has the old definer. The rows of those 103 were in `events`, and missing from `revenue`. INSERTs that take longer need a longer pause. If your runbook hits that moment, quest says so and does not count it: it would be bad luck, and not a mistake that shows every time.

**The audit** goes by the `columns` of `system.query_log`. Searching the text for "email" misses `SELECT *`, finds comments, and accuses a colleague whose query was refused. Two limits to know: a read through a view with a definer is logged with the view's columns (`game.some_view.email`), and `forwarded_for` is what the proxy says, so it is worth as much as your proxy.

> 🔐 In a real studio, logins come from LDAP, from certificates, or from short-lived tokens, and nobody types passwords into a script. The questions stay the same: what else depends on this account, who shares this secret, and who is already inside?

## Official docs

- [Access control and account management](https://clickhouse.com/docs/concepts/features/security/access-rights)
- [GRANT](https://clickhouse.com/docs/reference/statements/grant), [REVOKE](https://clickhouse.com/docs/reference/statements/revoke), [SHOW GRANTS](https://clickhouse.com/docs/reference/statements/show)
- [CREATE USER](https://clickhouse.com/docs/reference/statements/create/user), [ALTER USER](https://clickhouse.com/docs/reference/statements/alter/user), [CREATE ROLE](https://clickhouse.com/docs/reference/statements/create/role)
- [CREATE ROW POLICY](https://clickhouse.com/docs/reference/statements/create/row-policy)
- [CREATE VIEW: SQL security](https://clickhouse.com/docs/reference/statements/create/view)
- [system.query_log](https://clickhouse.com/docs/reference/system-tables/query_log), [system.session_log](https://clickhouse.com/docs/reference/system-tables/session_log)
