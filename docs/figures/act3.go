package figures

func l9For() *Fig {
	return New("l9-for", "A short harmless peak ends while the alert is pending; a real incident lasts and fires after the waiting time",
		"n=number", "z=without for", "f=with for: 5s").
		Bar("n", 0, 12, Green, "").Step(1, "n", 16, Orange, ">a merge").Bar("n", 20, 28, Orange, "").Bar("n", 29, 52, Green, "fine").Step(2, "n", 56, Red, ">an incident").Bar("n", 60, 100, Red, "too high").
		Step(3, "z", 22, Red, "_wakes somebody for nothing").Bar("z", 60, 100, Red, "firing").
		Bar("f", 20, 28, Gray, "").Note("f", 24, "_pending").Bar("f", 60, 72, Gray, "pending").Step(4, "f", 76, Green, "").Bar("f", 80, 100, Green, "firing")
}

func l9Silence() *Fig {
	return New("l9-silence", "A dead server sends no numbers, so a rule on one of its metrics has no result, as if all were well; up is 0",
		"s=server 2", "r=rule on|its metric", "u=rule on up").
		Bar("s", 0, 38, Green, "sends numbers").Step(1, "s", 42, Red, ">crash").
		Bar("r", 0, 38, Gray, "no result: all is well").Step(2, "r", 42, Red, "").Bar("r", 46, 100, Red, "no result: \"all is well\"").
		Bar("u", 0, 38, Gray, "up is 1").Step(3, "u", 42, Green, "").Bar("u", 46, 100, Green, "up is 0: fires")
}

func l10Snapshot() *Fig {
	return New("l10-snapshot", "A snapshot costs nothing at first; when the table lets go of its files, the snapshot still holds them, and the space does not come back",
		"t=table", "s=snapshot|shadow/", "d=disk").
		Bar("t", 0, 56, Blue, "has the files").Step(1, "s", 16, Orange, "_>FREEZE: hard links to the same files").
		Bar("d", 0, 56, Orange, "the files, once").Bar("d", 64, 100, Red, "no space came back").
		Step(2, "t", 60, Blue, ">DROP TABLE").Bar("s", 64, 100, Red, "still has them").Step(3, "d", 60, Red, "")
}

func l10FullDisk() *Fig {
	return NewMap("l10-full-disk", "A merge or a mutation writes the new part before the old ones go, so it needs room that a full disk does not have",
		"# With room", "a=disk", "# Full", "b=disk").
		Bar("a", 0, 40, Blue, "old parts").Bar("a", 41, 66, Green, "new part").Step(1, "a", 72, Green, "=then the old ones go").
		Bar("b", 0, 66, Blue, "old parts").Step(2, "b", 72, Red, "=no room: refused")
}

func l11Overcommit() *Fig {
	return New("l11-overcommit", "When all queries together reach the server's limit, ClickHouse stops the largest one, not the one that asked last",
		"r=report", "d=dashboard", "i=INSERT", "s=server").
		Step(1, "r", 3, Blue, "").Bar("r", 7, 58, Blue, "takes more and more").Step(3, "r", 62, Red, ">stopped: the largest").
		Step(2, "i", 46, Orange, ">asks for a little").
		Bar("d", 24, 100, Green, "goes on").Bar("i", 66, 90, Green, "goes on").
		Bar("s", 0, 44, Green, "enough memory").Bar("s", 45, 60, Red, "full").Bar("s", 66, 100, Green, "enough again")
}

func l12Line() *Fig {
	return New("l12-line", "A mutation that cannot finish holds back every later one, while INSERTs and SELECTs go on as if nothing were wrong",
		"m=UPDATE", "d=DELETE", "i=INSERT, SELECT").
		Step(1, "m", 3, Blue, ">OK: on the list").Bar("m", 7, 16, Red, "fails").Bar("m", 24, 33, Red, "fails").Bar("m", 48, 57, Red, "fails").Bar("m", 86, 95, Red, "fails").
		Step(2, "d", 28, Red, ">OK: on the list").Bar("d", 32, 100, Red, "waits behind it").
		Bar("i", 0, 100, Green, "").Step(3, "i", 50, Green, "work, and nobody hears about it")
}

func l12Forgotten() *Fig {
	return NewMap("l12-forgotten", "Two replicas are read-only for different reasons: one cannot reach Keeper, the other one is not in Keeper's list any more",
		"# Keeper is away", "k=Keeper", "a=replica",
		"# Keeper forgot it", "l=Keeper", "b=replica").
		Bar("k", 0, 30, Red, "no majority").Bar("a", 0, 30, Orange, "read-only").Step(1, "a", 36, Orange, "=heals when Keeper is back").
		Bar("l", 0, 30, Green, "knows 1 and 3").Bar("b", 0, 30, Red, "2: read-only").Step(2, "b", 36, Red, "=stays like this until somebody acts")
}

func l13Obeys() *Fig {
	return New("l13-obeys", "Replicas repeat a wrong TRUNCATE within a second; only the copy that nobody changes still has the rows",
		"a=server 1", "b=servers 2, 3", "c=backup").
		Bar("a", 0, 48, Green, "all rows").Step(2, "a", 52, Red, ">TRUNCATE").Bar("a", 56, 100, Red, "empty").
		Arrow("a", 54, "b", 60, Red).Bar("b", 0, 60, Green, "all rows").Step(3, "b", 64, Red, "").Bar("b", 68, 100, Red, "empty").
		Step(1, "c", 24, Blue, "").Bar("c", 28, 100, Green, "all rows up to here")
}

func l13Chain() *Fig {
	return NewMap("l13-chain", "An incremental backup names files that lie in its base; when the base is gone, every backup built on it is incomplete",
		"# The chain", "a=monday", "b=tuesday", "c=wednesday",
		"# Monday is deleted", "d=tuesday", "e=wednesday").
		Bar("a", 0, 40, Green, "everything").Bar("b", 41, 52, Green, "new").Step(1, "b", 72, Green, "=monday + new files").
		Bar("c", 53, 64, Green, "new").Step(2, "c", 72, Green, "=tuesday + new files").
		Bar("d", 0, 40, Red, "missing").Bar("d", 41, 52, Gray, "new").Step(3, "d", 72, Red, "=cannot be restored").
		Bar("e", 0, 40, Red, "missing").Bar("e", 53, 64, Gray, "new").Step(4, "e", 72, Red, "=neither can this")
}
