package figures

func l6OnCluster() *Fig {
	return NewMap("l6-on-cluster", "ON CLUSTER makes three tables; only a replicated engine with the same path makes them copies of each other",
		"# MergeTree ON CLUSTER", "a1=server 1", "a2=server 2",
		"# ReplicatedMergeTree", "b1=server 1", "b2=server 2").
		Step(1, "a1", 3, Blue, "").Log("a1", 7, Cell{"row A", Blue}, Cell{"row B", Blue}).Step(2, "a2", 3, Red, "").Bar("a2", 7, 26, Gray, "empty").Note("a2", 32, "=a table of its own, with the same name").
		Step(3, "b1", 3, Blue, "").Log("b1", 7, Cell{"row A", Blue}, Cell{"row B", Blue}).Arrow("b1", 14, "b2", 14, Green).Step(4, "b2", 3, Green, "").Log("b2", 7, Cell{"row A", Green}, Cell{"row B", Green}).Note("b2", 32, "=fetched: the same path in Keeper")
}

func l6Quorum() *Fig {
	return New("l6-quorum", "Without a quorum OK comes before the second copy exists, and a lost disk takes the batch along; with one, OK waits for it",
		"# OK after one copy", "l=loader", "a=server 1", "b=server 2",
		"# insert_quorum = 2", "m=loader", "c=server 1", "d=server 2").
		Step(1, "l", 3, Blue, ">batch 7").Arrow("l", 3, "a", 8, Blue).Bar("a", 9, 40, Green, "has it").Arrow("a", 14, "l", 19, Green).Step(2, "l", 21, Green, "OK").
		Step(3, "a", 45, Red, ">disk is lost").Lost("a", 36, "b", 44).Bar("b", 50, 100, Red, "never got it").
		Step(4, "m", 3, Blue, ">batch 7").Arrow("m", 3, "c", 8, Blue).Bar("c", 9, 60, Green, "has it").Arrow("c", 16, "d", 24, Green).Bar("d", 25, 100, Green, "has it").
		Arrow("c", 32, "m", 38, Green).Step(5, "m", 40, Green, "OK").Crash("c", 66, ">disk is lost")
}

func l7Shards() *Fig {
	return NewMap("l7-shards", "Replicas each hold all rows; shards each hold a part, so a lost shard is a lost part",
		"# Three replicas", "a=server 1", "b=server 2", "c=server 3",
		"# Three shards", "d=server 1", "e=server 2", "f=server 3").
		Bar("a", 0, 48, Green, "all rows").Bar("b", 0, 48, Green, "all rows").Step(1, "b", 54, Green, "=any one of them can answer").Bar("c", 0, 48, Green, "all rows").
		Bar("d", 0, 16, Blue, "a third").Bar("e", 16, 32, Blue, "a third").Step(2, "e", 54, Red, "=one is off: a third is missing").Bar("f", 32, 48, Blue, "a third")
}

func l7Subquery() *Fig {
	return NewMap("l7-subquery", "A local subquery compares only what is on the same server; if a player's rows are on two servers, the pair is never found",
		"# Rows of Fox are spread", "a=server 1", "b=server 2",
		"# Rows of Fox are together", "c=server 1", "d=server 2").
		Log("a", 0, Cell{"Fox: login", Blue}).Step(1, "a", 46, Red, "=login, but no purchase here").
		Log("b", 0, Cell{"Fox: purchase", Orange}).Step(2, "b", 46, Red, "=purchase, but no login here").
		Log("c", 0, Cell{"Fox: login", Blue}, Cell{"Fox: purchase", Orange}).Step(3, "c", 46, Green, "=finds the pair").
		Log("d", 0, Cell{"Owl: login", Blue}).Step(4, "d", 46, Green, "=no pair, and none is missing")
}

func l7Queue() *Fig {
	return New("l7-queue", "In the background, the server says OK while the other shards' rows are still in its queue; a query meanwhile misses them",
		"l=loader", "a=server 1", "b=server 2", "q=query").
		Step(1, "l", 3, Blue, ">INSERT").Arrow("l", 3, "a", 8, Blue).Bar("a", 9, 58, Orange, "own rows, and a queue for server 2").
		Arrow("a", 13, "l", 18, Green).Step(2, "l", 20, Green, "OK").
		Bar("b", 0, 62, Gray, "does not have them yet").Step(3, "q", 40, Red, "_too few rows").
		Arrow("a", 56, "b", 65, Green).Step(4, "b", 67, Green, "").Bar("b", 70, 100, Green, "has its rows")
}

func l8Note() *Fig {
	return New("l8-note", "ON CLUSTER leaves the statement in Keeper; a server that is away runs it later, although the waiting ended in an error",
		"y=you", "k=Keeper's queue", "s1=servers 1, 2", "s3=server 3").
		Step(1, "y", 3, Blue, ">ALTER ... ON CLUSTER").Arrow("y", 3, "k", 8, Blue).Bar("k", 9, 100, Blue, "the note").
		Arrow("k", 14, "s1", 20, Green).Step(2, "s1", 22, Green, "_done").
		Bar("s3", 0, 68, Red, "away").Step(3, "y", 52, Red, "error: waited for 180 s").
		Arrow("k", 66, "s3", 73, Green).Step(4, "s3", 75, Green, "_done, later")
}

func l8Ready() *Fig {
	return New("l8-ready", "A server that answers may still have to fetch what it missed; stopping the next one now leaves one full copy",
		"a=server 1", "b=server 2", "c=server 3").
		Bar("a", 0, 12, Green, "").Step(1, "a", 16, Gray, "").Bar("a", 20, 32, Gray, "off").Step(2, "a", 36, Orange, ">SELECT 1 works").Bar("a", 40, 68, Orange, "fetches").Step(4, "a", 72, Green, ">queue is empty").Bar("a", 76, 100, Green, "ready").
		Bar("b", 0, 44, Green, "all rows").Step(3, "b", 48, Red, ">too early").Bar("b", 52, 68, Red, "off").
		Bar("c", 0, 100, Green, "all rows: for a while, the only one")
}

func l8NewShard() *Fig {
	return NewMap("l8-new-shard", "After a third shard is added, old rows stay where they were, and a player's old and new rows are on different servers",
		"# Two shards", "a=server 1", "b=server 2",
		"# A third one is added", "c=server 1", "d=server 2", "e=server 3").
		Bar("a", 0, 30, Blue, "old rows").Bar("b", 0, 30, Blue, "old rows of Fox").
		Bar("c", 0, 30, Blue, "old rows").Bar("c", 31, 41, Green, "new").
		Bar("d", 0, 30, Red, "old rows of Fox").Bar("d", 31, 41, Green, "new").Step(1, "d", 48, Red, "=as full as before").
		Bar("e", 0, 20, Red, "new: Fox").Step(2, "e", 48, Red, "=Fox is on two servers now")
}
