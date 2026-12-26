package figures

func l14View() *Fig {
	return NewMap("l14-view", "A view runs with the rights of whoever asks, so the reader needs the table as well; with a definer, a right on the view is enough",
		"# SQL SECURITY INVOKER", "a=analyst", "v=view", "t=table",
		"# SQL SECURITY DEFINER", "b=analyst", "w=view", "u=table").
		Step(1, "a", 3, Blue, "=may read the view").Arrow("a", 3, "v", 6, Green).Bar("v", 0, 22, Green, "runs as analyst").Lost("v", 10, "t", 10).Bar("t", 0, 22, Orange, "all columns").Step(2, "t", 28, Red, "=refused: analyst may not read it").
		Step(3, "b", 3, Blue, "=may read the view").Arrow("b", 3, "w", 6, Green).Bar("w", 0, 22, Green, "runs as owner").Arrow("w", 10, "u", 10, Green).Bar("u", 0, 22, Orange, "all columns").Step(4, "u", 28, Green, "=owner may, and only the view's rows come out")
}

func l14Rotate() *Fig {
	return New("l14-rotate", "If the old password ends at the moment the new one begins, programs that still use it are locked out; with both for a while, nobody is",
		"# One password", "p=account", "a=loader",
		"# Two for a while", "q=account", "b=loader").
		Bar("p", 0, 34, Blue, "old").Bar("p", 35, 100, Green, "new").
		Bar("a", 0, 34, Green, "old: works").Step(1, "a", 38, Red, "").Bar("a", 42, 66, Red, "old: refused").Bar("a", 67, 100, Green, "new: works").
		Bar("q", 0, 34, Blue, "old").Bar("q", 35, 80, Orange, "old and new").Bar("q", 81, 100, Green, "new").
		Bar("b", 0, 58, Green, "old: works").Step(2, "b", 62, Green, "").Bar("b", 66, 100, Green, "new: works")
}

func l15LateCommit() *Fig {
	return New("l15-late-commit", "A change gets its time when the statement runs and becomes visible when the transaction commits; a sync in between never sees it",
		"o=order 7", "p=order 8", "s=sync").
		Step(1, "o", 6, Blue, ">changed, 12:00:05").Bar("o", 10, 68, Gray, "not committed: nobody sees it").
		Step(2, "p", 28, Green, ">changed, 12:00:10").
		Step(3, "s", 40, Blue, "_newest row: 12:00:10").
		Step(4, "o", 72, Green, ">visible, as 12:00:05").
		Step(5, "s", 88, Red, "_<asks for later than 12:00:10")
}

func l15Deleted() *Fig {
	return New("l15-deleted", "A deleted row is not among the changed rows, so its copy stays and counts",
		"m=MySQL", "s=sync", "c=ClickHouse").
		Bar("m", 0, 40, Blue, "orders 7, 8").Step(1, "m", 44, Orange, ">DELETE 8").Bar("m", 50, 100, Blue, "order 7").
		Arrow("m", 10, "s", 14, Blue).Arrow("s", 16, "c", 20, Blue).
		Step(2, "s", 62, Red, "what has changed? nothing").
		Bar("c", 21, 100, Red, "orders 7, 8").Step(3, "c", 16, Red, "")
}

func l16Tables() *Fig {
	return NewMap("l16-tables", "The Kafka table and the view keep nothing; only the MergeTree table keeps rows, and a row that no view wants is gone",
		"k=Kafka table", "v=view", "t=MergeTree").
		Step(1, "k", 3, Blue, "").Log("k", 7, Cell{"buy", Blue}, Cell{"login", Orange}, Cell{"buy", Blue}).Note("k", 40, "=keeps nothing").
		Arrow("k", 10, "v", 10, Blue).Step(2, "v", 3, Red, "").Log("v", 7, Cell{"buy", Blue}, Cell{"buy", Blue}).Note("v", 40, "=wants only buy: login is read, and gone").
		Arrow("v", 10, "t", 10, Green).Step(3, "t", 3, Green, "").Log("t", 7, Cell{"buy", Green}, Cell{"buy", Green}).Note("t", 40, "=keeps these")
}

func l16AtLeastOnce() *Fig {
	return New("l16-at-least-once", "A crash after the block is written and before the offsets are committed makes the messages come twice, in another block",
		"c=ClickHouse", "t=table", "k=Kafka|offsets").
		Step(1, "c", 3, Blue, ">reads 1 to 5").Arrow("c", 3, "t", 10, Blue).Step(2, "t", 12, Green, "").Log("t", 15, Cell{"1 to 5", Green}).
		Step(3, "c", 34, Red, ">crash before the commit").Bar("k", 0, 100, Gray, "still at 0").
		Step(4, "c", 72, Orange, ">reads 1 to 7").Arrow("c", 72, "t", 78, Red).Step(5, "t", 80, Red, "").Log("t", 83, Cell{"1 to 7", Red})
}

func l17Ready() *Fig {
	return NewMap("l17-ready", "The program behind the wall asks the next server after an error, and shows any number it gets, whether it is right or wrong",
		"# A server answers with an error", "a=server 1", "b=server 2", "w=wall",
		"# A server answers with a number", "c=server 1", "v=wall").
		Bar("a", 0, 16, Orange, "error").Step(1, "a", 22, Green, "=honest: the wall asks the next one").
		Bar("b", 0, 16, Green, "1,204").Bar("w", 0, 16, Green, "1,204").
		Bar("c", 0, 16, Red, "any number").Step(2, "c", 22, Red, "=nobody asks whether it is complete").
		Bar("v", 0, 16, Red, "any number").Step(3, "v", 22, Red, "=shown to everybody")
}
