package figures

func l1Columns() *Fig {
	return NewMap("l1-columns", "To add up one column, a row store reads every row completely, and a column store reads one file",
		"# Rows together", "r=one file",
		"# Columns together", "t=time", "p=player", "a=amount").
		Log("r", 0, Cell{"time", Red}, Cell{"player", Red}, Cell{"amount", Red}, Cell{"time", Red}, Cell{"player", Red}, Cell{"amount", Red}).
		Step(1, "r", 62, Red, "=sum(amount) reads all").
		Log("t", 0, Cell{"time", Gray}, Cell{"time", Gray}, Cell{"time", Gray}).Step(3, "t", 62, Gray, "=not read").
		Log("p", 0, Cell{"player", Gray}, Cell{"player", Gray}, Cell{"player", Gray}).
		Log("a", 0, Cell{"amount", Green}, Cell{"amount", Green}, Cell{"amount", Green}).Step(2, "a", 62, Green, "=sum(amount) reads this")
}

func l2Parts() *Fig {
	return New("l2-parts", "Many small INSERTs make parts faster than merges remove them; one INSERT with the same rows makes one part",
		"# Four INSERTs of 10 rows", "a=parts", "m=merges",
		"# One INSERT of 40 rows", "b=parts").
		Step(1, "a", 3, Blue, "").Log("a", 7, Cell{"10", Blue}).Log("a", 18, Cell{"10", Blue}).Log("a", 29, Cell{"10", Blue}).Log("a", 40, Cell{"10", Blue}).
		Arrow("a", 32, "m", 40, Orange).Step(2, "m", 43, Orange, "").Log("m", 47, Cell{"30", Orange}).
		Arrow("a", 44, "m", 60, Red).Step(3, "m", 63, Red, "").Log("m", 67, Cell{"40: written three times", Red}).
		Step(4, "b", 3, Green, "").Log("b", 7, Cell{"40: written once", Green})
}

func l2OK() *Fig {
	return New("l2-ok", "Where the rows are when the server says OK decides what a crash right after it takes away",
		"l=loader", "f=waits for flush", "n=does not wait").
		Step(1, "l", 3, Blue, ">INSERT").Arrow("l", 3, "f", 7, Blue).Bar("f", 8, 30, Orange, "in a buffer").Bar("f", 31, 100, Green, "in a part on disk").
		Arrow("f", 34, "l", 39, Green).Step(2, "l", 41, Green, "OK").
		Bar("n", 8, 56, Orange, "in a buffer").Step(3, "n", 60, Red, "").Bar("n", 64, 100, Red, "gone, after an OK").
		Crash("l", 60, "server crashes")
}

func l2Retry() *Fig {
	return New("l2-retry", "A repeated INSERT with the same rows is recognized; the same rows cut into two INSERTs are two new blocks and stored twice",
		"# The same block again", "a=client", "s=table",
		"# The same rows, cut in two", "b=client", "t=table").
		Step(1, "a", 3, Blue, ">1,000 rows").Arrow("a", 3, "s", 8, Blue).Log("s", 9, Cell{"1,000", Green}).Lost("s", 20, "a", 28).
		Step(2, "a", 44, Orange, ">the same 1,000 rows").Arrow("a", 44, "s", 50, Orange).Step(3, "s", 52, Green, "_>same hash: OK, stores nothing").
		Step(4, "b", 3, Blue, ">1,000 rows").Arrow("b", 3, "t", 8, Blue).Log("t", 9, Cell{"1,000", Green}).Lost("t", 20, "b", 28).
		Step(5, "b", 44, Orange, ">500 rows, and 500 rows").Arrow("b", 44, "t", 50, Red).Step(6, "t", 52, Red, "_<two new hashes").Log("t", 56, Cell{"500", Red}, Cell{"500", Red}).Note("t", 72, ">all rows are there twice")
}

func l3Granules() *Fig {
	return NewMap("l3-granules", "With the rows in the order of time, a filter on the time reads a few granules, and a filter on the player reads all of them",
		"# WHERE event_time ...", "a=granules", "# WHERE player_id = ...", "b=granules").
		Log("a", 0, Cell{"00:00", Gray}, Cell{"00:35", Gray}, Cell{"01:10", Green}, Cell{"01:45", Green}, Cell{"02:20", Gray}, Cell{"02:55", Gray}).Step(1, "a", 66, Green, "=reads two").
		Log("b", 0, Cell{"00:00", Red}, Cell{"00:35", Red}, Cell{"01:10", Red}, Cell{"01:45", Red}, Cell{"02:20", Red}, Cell{"02:55", Red}).Step(2, "b", 66, Red, "=reads every one")
}

func l3KeyOrder() *Fig {
	return NewMap("l3-key-order", "The rows of one country with two orders of the key: with the country first they are one block, with the level first they are everywhere",
		"# ORDER BY level, country", "a=rows",
		"# ORDER BY country, level", "b=rows").
		Log("a", 0, Cell{"1 DE", Gray}, Cell{"1 KR", Red}, Cell{"2 DE", Gray}, Cell{"2 KR", Red}, Cell{"3 DE", Gray}, Cell{"3 KR", Red}).
		Step(1, "a", 54, Red, "=country = 'KR': everywhere").
		Log("b", 0, Cell{"DE 1", Gray}, Cell{"DE 2", Gray}, Cell{"DE 3", Gray}, Cell{"KR 1", Green}, Cell{"KR 2", Green}, Cell{"KR 3", Green}).
		Step(2, "b", 54, Green, "=country = 'KR': one block")
}

func l4Version() *Fig {
	return New("l4-version", "The refund arrives before a retried payment; without a version the last arrival stays, with one the newest change stays",
		"q=arrives", "n=no version", "v=by version|updated_at").
		Step(1, "q", 8, Green, "refunded, 12:05").Step(2, "q", 44, Orange, "paid, 12:00, sent again").
		Log("n", 6, Cell{"refunded", Green}).Log("n", 42, Cell{"paid", Orange}).Step(3, "n", 66, Red, ">merge").Log("n", 70, Cell{"paid", Red}).
		Log("v", 6, Cell{"refunded", Green}).Log("v", 42, Cell{"paid", Orange}).Step(4, "v", 66, Green, ">merge").Log("v", 70, Cell{"refunded", Green})
}

func l4Partitions() *Fig {
	return NewMap("l4-partitions", "Merges never cross partitions: two versions of an order in two months are never brought together",
		"# One partition", "a=all",
		"# A partition per month", "o=October", "n=November").
		Log("a", 0, Cell{"7: paid", Orange}, Cell{"7: refunded", Green}).Flow("a", 28, 44, Green, "merge").Log("a", 45, Cell{"7: refunded", Green}).Step(1, "a", 66, Green, "=one row").
		Log("o", 0, Cell{"7: paid", Red}).Flow("o", 28, 44, Gray, "merge").Log("o", 45, Cell{"7: paid", Red}).Step(2, "o", 66, Red, "=the old row stays").
		Log("n", 0, Cell{"7: refunded", Green}).Flow("n", 28, 44, Gray, "merge").Log("n", 45, Cell{"7: refunded", Green})
}

func l5Trigger() *Fig {
	return New("l5-trigger", "A materialized view sees the rows of each INSERT; it does not see older rows or later changes",
		"e=game_events", "v=view", "r=revenue").
		Log("e", 0, Cell{"old rows", Gray}).Step(1, "v", 20, Blue, "created").
		Step(2, "e", 34, Blue, "INSERT").Arrow("e", 34, "v", 40, Blue).Arrow("v", 42, "r", 48, Green).Step(3, "r", 50, Green, "_a few rows").
		Step(4, "e", 72, Red, "DELETE").Lost("e", 72, "v", 78).Note("r", 80, "_still counts them")
}

func l5States() *Fig {
	return NewMap("l5-states", "Numbers of different buyers cannot be added up, because somebody may be in both; states still know the values and can be merged",
		"# Finished numbers", "a=uniqExact",
		"# States", "b=uniqExactState").
		Log("a", 0, Cell{"2", Blue}, Cell{"2", Blue}).Flow("a", 34, 50, Red, "sum").Log("a", 52, Cell{"4", Red}).Step(1, "a", 64, Red, "=Fox counts twice").
		Log("b", 0, Cell{"Fox, Owl", Blue}, Cell{"Fox, Elk", Blue}).Flow("b", 34, 50, Green, "merge").Log("b", 52, Cell{"3", Green}).Step(2, "b", 64, Green, "=Fox counts once")
}

func l5Repeat() *Fig {
	return New("l5-repeat", "A repeated block is skipped in the source table, but the view runs again, and its target has to recognize the block on its own",
		"l=loader", "e=game_events|remembers", "r=totals|do not").
		Step(1, "l", 3, Blue, ">batch 7").Arrow("l", 3, "e", 9, Blue).Log("e", 10, Cell{"batch 7", Green}).Arrow("e", 16, "r", 24, Blue).Log("r", 25, Cell{"+ 500", Green}).
		Step(2, "l", 46, Orange, ">no answer: batch 7 again").Arrow("l", 46, "e", 52, Orange).Step(3, "e", 54, Green, "").Note("e", 58, ">known: skipped").
		Arrow("e", 56, "r", 66, Red).Log("r", 67, Cell{"+ 500", Red}).Step(4, "r", 80, Red, "_counted twice")
}
