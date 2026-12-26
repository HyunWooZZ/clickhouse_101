# 설계

> 가상 게임 스튜디오의 온콜 데이터 엔지니어가 되어, 장애가 주입되는 동안 분석 테이블을 정확하고 빠르게 지키며 ClickHouse를 익히는 학습 게임.
> 기준일 2026-12, ClickHouse 26.8 LTS. 틀은 [Kafka Quest](https://github.com/HyunWooZZ/kafka_101)에서 가져왔고, 이 문서는 **다르게 정한 것과 그 근거**를 중심으로 적는다.

## 1. 원칙

1. **공식 문서 + 실측.** ClickHouse에는 『카프카 핵심 가이드』처럼 장 순서를 빌릴 만한 표준서를 찾지 못했다. 그래서 공식 문서를 뼈대로 쓰고, 가이드에 적는 동작은 고정한 버전에서 직접 재 본 것만 쓴다. 릴리스가 잦아 몇 달 전 글도 틀리기 때문이다([5절](#5)).
2. **채점은 장부로.** 게임 서버가 넘긴 이벤트를 ledger에 적고, referee가 테이블과 대조해 유실과 중복을 센다.
3. **시간 대신 비용을 잰다.** 쿼리 시간은 노트북과 CI에서 크게 다르다. 읽은 행 수와 만든 파트 수는 `system.query_log`와 `system.part_log`에 남고 어디서나 거의 같다. 시간은 SLA에 있는 것(테이블이 얼마나 뒤처졌는가)만 넉넉한 한도로 잰다.
4. **장애는 정확한 순간에 일으킨다.** 틀린 프로그램이 운 좋게 통과하면 레벨이 아니다([4절](#4)).
5. **코드는 학습자가 AI 없이 쓴다.** `TODO`가 있는 시작 코드, 개념과 공식 문서를 가리키는 힌트, 통과한 뒤 비교하는 참고 구현.

## 2. 구조

```
게임 서버 (quest) ──stdin──▶ 학습자 프로그램 ──HTTP──▶ 프록시 (quest) ──▶ ClickHouse (프로세스 하나)
      │                                              │                        │
      │ ledger: 넘겨준 이벤트                          └ 응답 끊기, 크래시 시점    │ SIGKILL, 재시작
      └────────────────▶ referee ◀──── 테이블, part_log, query_log ───────────┘
                            │
                     SLI vs SLO → 점수 (record/)
```

| 부분 | 어디에 | Kafka Quest와 비교 |
|---|---|---|
| 게임 서버, 다이얼, ledger | `internal/sim`, `chaos`, `gen`, `ledger` | 거의 그대로. ledger에서 파티션과 오프셋을 뺐다 |
| 안내서, 힌트, 노트, 진행도, 퀘스트 페이지 | `internal/quest` | 그대로. 화면 길이, 힌트 누출, 쉬운 말 설명을 검사하는 테스트도 함께 |
| 서버 제어 | `internal/lab` | 새로 썼다 (k3s + Strimzi 대신) |
| 응답을 끊는 프록시 | `internal/quest/proxy.go` | 새로 썼다 |
| referee | `internal/referee` | 새로 썼다 |
| 학습자용 Java 라이브러리 | `java/studio` | `Flags`, `GameServer`는 그대로, `ClickHouse`는 새로 |

엔진을 공용 라이브러리로 나누지 않고 복사했다. `Run` 정의와 실행기가 제품마다 달라서, 무엇이 정말 공통인지는 Act 2까지 만들어 봐야 안다.

## 3. 결정 기록

| 결정 | 선택 | 다른 선택지와 버린 이유 |
|---|---|---|
| 실행 환경 | `quest`가 ClickHouse 바이너리를 직접 띄운다 | k3s + operator(8 GB Mac에서 못 돌고, 단일 서버를 배우는 Act 1에는 과하다. Act 4에서 쓴다) / Docker(포트 프록시가 죽은 서버로 가는 연결을 받아 준다. Kafka Quest에서 겪은 문제) |
| 버전 | 26.8.74.6 LTS 고정, SHA-256 확인 | 최신 stable(매달 바뀌어 가이드의 실측이 낡는다) |
| 서버 위치 | `.quest/server/`, 포트 28123(HTTP)과 29000(TCP) | 기본 포트(학습자의 다른 ClickHouse와 부딪친다) |
| 학습자 언어 | 테이블과 쿼리는 SQL, 적재 프로그램은 Java | 전부 SQL(재시도와 배치를 가르칠 수 없다) / Python, Go(Kafka Quest와 이어지지 않는다) |
| Java에서 ClickHouse로 | HTTP 요청 하나를 보내는 작은 `studio.ClickHouse` | 공식 클라이언트(배치와 재시도를 대신해 주어 배울 것이 가려진다. Act 2에서 다룬다) |
| 채점 저장소 | 학습자의 테이블 자체 | 별도 DB(필요 없다) |
| 대량 데이터 | 1천만 행을 서버 안에서 행 번호의 해시로 만든다. 내려받을 파일이 없고 어디서나 같다 | CSV ledger(너무 무겁다) / 공개 데이터셋(내려받아야 하고 이야기와 맞지 않는다) |
| L5의 적재 | `quest`가 직접 한다 | 학습자의 L2 코드(L2를 못 풀면 막힌다) / 완성된 코드 제공(L2의 답이 된다) |
| 퀘스트 데이터베이스 | `studio`. 실행 전마다 비운다 | `default`(학습자가 만들어 둔 테이블이 지워진다) |
| 레벨 검증 | 변형마다 복사본과 서버를 따로 | 작업 폴더에서 바로(학습자 파일을 덮어쓰고, 동시에 못 돌린다) |

| 클러스터 (L6부터) | 같은 바이너리를 세 개 띄운다. 서버마다 포트, 디스크로 쓸 폴더, 내장 Keeper가 따로 있다. 8 GB Mac에서 약 3~6초에 뜨고 서버당 약 500 MB를 쓴다(GitHub Actions의 x86-64에서는 약 740 MB) | k3s + operator(8 GB에서 못 돈다. operator는 나중에 다룬다) / Keeper 하나만(과반 상실을 겪을 수 없다) |
| 클러스터 퀘스트의 시작 상태 | 채점할 때마다 디스크를 비우고 새로 띄운다 | 테이블만 지우기(사라진 복제본의 기록이 Keeper에 남아 다음 실행이 실패한다) |

| 알람 (L9) | 진짜 Prometheus를 실행 파일로 띄우고(3.17.0, SHA-256 확인) 학습자가 규칙 파일을 쓴다. 1초마다 수집하고, 퀘스트가 끝나도 그 밤의 기록을 볼 수 있게 켜 둔다 | 우리가 만든 규칙 언어(실무에서 못 쓴다) / Alertmanager까지(묶기와 전달은 배울 것이 따로 있다) / Grafana(그래프는 Prometheus 화면으로 충분하다) |

| MySQL (L15)과 Kafka (L16) | 둘 다 Docker 없이 실행 파일로 띄운다. 필요할 때만 `make tools-mysql`(macOS 167 MB, Linux 61 MB), `make tools-kafka`(130 MB)로 받는다. 서명 대신 체크섬을 고정했다 | 처음부터 함께 받기(대부분의 레벨에는 필요 없다) / MariaDB(macOS용 공식 실행 파일이 필요했다) / Debezium(CDC는 가이드에서만 소개한다) |

## 4. 장애를 공정하게 만들기 {#4}

모두 L2를 만들면서 실제로 겪은 문제다.

| 문제 | 일어난 일 | 해결 |
|---|---|---|
| 감시 프로세스 | 서버는 watchdog의 자식으로 뜬다. 우리가 띄운 프로세스를 SIGKILL하면 watchdog만 죽고 서버는 계속 데이터를 받았다. 크래시가 한 번도 일어나지 않은 셈이다 | `CLICKHOUSE_WATCHDOG_ENABLE=0`. 죽인 뒤 프로세스와 포트가 사라진 것을 확인하고, 이를 테스트로 고정 |
| 크래시 시점 | `wait_for_async_insert=0`은 버퍼에 있는 동안 죽어야만 유실된다. 1초에 한 번 보내면 ClickHouse가 기다리지 않고 바로 써서, 응답 후 2~5 ms면 이미 디스크에 있다. 처음에는 응답 직후 `ps`로 프로세스를 확인하고 죽였는데, GitHub Actions에서 한 번 늦어 오답이 통과했다 | 프록시가 성공 응답을 본 직후, 프로그램에 전하기 전에 죽인다. 죽일 프로세스는 미리 찾아 두고, 그 INSERT만 고정 대기(200 ms)로 버퍼링하게 한다. 50 ms 늦게 죽여도 모두 잃는지 테스트로 고정 |
| 저장됐지만 답이 없는 INSERT | SIGKILL만으로는 거의 생기지 않았다(실측 800행 중 0행). 중복을 막지 않은 오답이 통과한다 | 프록시가 저장이 끝난 INSERT의 응답을 버린다 |
| 느린 종료 | 유휴 연결이 하나만 있어도 서버가 끝날 때 30초를 기다린다 | quest는 연결을 남기지 않고, 랩 설정에서 대기를 2초로 줄인다 |
| 한도가 정답 하나에 맞춰짐 | L3-3에서 설계가 다른 정당한 풀이(주 단위 파티션, 385,000행)가 한도 300,000에 걸려 떨어졌다 | 다른 설계도 변형으로 넣고 통과를 요구한다. 한도는 가장 비싼 정당한 풀이와 가장 싼 오답(1,458,000행) 사이에 둔다 |
| 머지의 운 | 합산을 빠뜨린 쿼리도 백그라운드 머지가 끝나면 맞는 답을 낸다 | 집계와 갱신 퀘스트는 채점하는 동안 머지를 멈추고, L4는 머지 전과 후를 따로 잰다 |
| 검증 도구의 거짓 성공 | 돌고 있는 스크립트를 고치자 문법 오류로 중간에 죽었는데 종료 코드는 0이었다(`trap`이 걸린 bash 3.2) | 파일 전체를 먼저 읽게 하고, 끝까지 가지 못하면 실패로 처리하고, 결과 수가 `expect.txt`의 줄 수와 같은지 센다 |
| 두 레벨만 돌고 통과한 `main` | 합칠 때 정답을 옮기는 워크플로와 `main`의 검증이 동시에 시작해, 검증이 옛 정답을 읽었다. 정답이 없는 레벨에서 스크립트가 실패했지만 `\| tee`가 실패를 가려, 105개 중 10개 작업만 돌고 초록색이 됐다 | 정답이 옮겨질 때까지 기다리고, `pipefail`로 스크립트의 실패를 드러낸다 |
| 가이드와 다른 잣대 | L1에서 가이드는 `EXPLAIN indexes = 1`로 답을 찾게 하고 채점기는 `EXPLAIN ESTIMATE`로 셌다. 두 값이 달라 옳은 답이 떨어졌다 | 채점기도 가이드가 가르치는 명령으로 정답을 구한다 |
| 복제가 너무 빠름 | 서버 사이에서 파트는 몇 ms면 복사된다. 응답 직후에 죽여도 `insert_quorum` 없는 오답이 운 좋게 살아남는다 | 잃을 서버의 마지막 배치 동안만 복제 전송을 멈춘다(`SYSTEM STOP REPLICATED SENDS`). 두 번째 사본을 기다리는 INSERT는 1초 뒤 전송이 풀려야 응답을 받는다 |
| 남의 메모리까지 센 한도 | Linux에서 ClickHouse는 자기 메모리가 아니라 **cgroup 전체**의 사용량을 한도와 비교한다. 서버 여러 대와 JVM이 한 cgroup에 있으면 합계가 한도를 넘는 순간 모든 서버가 `SELECT 1`도 거절한다. GitHub Actions에서 클러스터 두 개를 나란히 검증할 때만 드러났다 | `memory_worker_use_cgroup=false`. 한도 450 MB로 낮춘 컨테이너에서 기본값은 30번 중 9번 거절, 끄면 0번 |
| 리더였는지에 따라 다른 지연 | 멈춘 서버가 Keeper의 리더였으면 남은 서버들이 5~8초 동안 INSERT를 받지 못한다. GitHub Actions에서 정답의 지연이 1.0초와 7.8초로 갈려 한도 10초에 가까웠다 | 한도를 L6-2는 20초, L6-3은 15초로 두고, L6-3에서 서버가 없는 시간을 20초로 늘려 모두 기다리는 오답과 벌려 둔다 |
| 아직 살아 있는 이름 | 죽은 서버의 Keeper 세션이 끝나기 전에는 옳은 복구 절차도 `Can't drop replica ... because it's active`로 거절된다 | 세션 시간을 5초로 줄이고, quest가 세션이 끝난 것을 확인한 뒤 새 서버를 띄운다 |
| 재현되지 않는 함정 | L7의 보스전은 "멈춘 샤드 때문에 배치의 일부만 저장된다"로 만들려 했다. 26.8은 모든 샤드에 연결된 뒤에 쓰기 시작해서, `SIGSTOP`으로 멈춰 봐도 일부만 저장되지 않았다 | 그 함정을 버리고 실제로 재현된 세 가지(너무 이른 OK, 건너뛴 샤드, 다시 보낸 배치)로 바꿨다 |
| 늦게 남는 로그 | 다른 서버가 `QueryFinish`를 적기 전에 답이 먼저 온다. 질문받은 서버 수가 3 대신 2로 세어졌다 | 다른 서버는 `QueryStart`로 센다 |
| 운으로 울리는 알람 | L9의 물려받은 규칙을 처음에는 `ZooKeeperSession == 0`으로 했다. 잠깐 0이 되는 순간에 울려서, 고치지 않은 학습자도 가끔 통과할 수 있었다 | 측정 내내 0이던 `FailedInsertQuery`로 바꿨다. 침묵이 확실한 규칙이라야 함정이 된다 |
| 고정된 크기의 디스크 (L10) | 작은 디스크를 진짜로 만들려면 root가 필요하다. `keep_free_space_bytes`로 여유 공간을 숨길 수 있지만, 다른 프로그램이 파일을 쓰면 몇 초 만에 230 MB가 어긋났다 | quest가 0.1초마다 실제 여유 공간과 폴더 크기를 재서 이 값을 고치고 `SYSTEM RELOAD CONFIG`를 보낸다. 하드 링크는 한 번만 센다 |
| 우연히 들어간 INSERT 하나 | 꽉 찬 디스크에서도 작은 INSERT가 가끔 들어간다. 처음에는 이것을 복구로 세어, 고치지 않은 런북이 0.4초 만에 복구한 것으로 나왔다 | 마지막 거절까지를 막힌 시간으로 세고, 4초 동안 거절이 없어야 복구로 본다 |
| 느린 기계에서 길어진 재시작 | L9의 무해한 재시작은 보통 4초인데, 바쁜 실행기에서 10초가 걸려 옳은 알람(8초 뒤 호출)이 헛알람으로 세어졌다. 세 번의 실행 중 한 번이었다 | 재시작이 계획한 6초를 넘기면, 6초를 기다린 뒤의 호출은 헛알람으로 세지 않는다. 바로 울리는 규칙은 그대로 떨어진다 |
| 작은 INSERT는 멈추지 않는다 (L11) | 서버가 가득 차도 124 MB짜리 INSERT는 거의 거절되지 않았다. 26.8은 가장 큰 쿼리를 멈춘다 | 적재에 Materialized View를 붙여 460 MB로 만들어 가장 큰 쿼리가 되게 했다 |
| 돌려준 메모리 (L11) | 쿼리가 돌려준 메모리도 한동안 한도에 잡혀, 쿼리는 1.2 GiB인데 서버는 1.88 GiB로 보고 정답까지 거절됐다 | L11-3 동안만 `config.d`로 곧바로 돌려주게 한다. 늘 켜 두면 쿼리가 1.6~1.8배 느려져 공용 설정에는 넣지 않았다 |
| 기계 속도에 달린 정답 (L11) | 사용자 한도만 건 풀이는 분석가끼리 서로 멈춰, 느린 실행기에서는 보고서 25건 중 1건만 끝났다 | "도중에 멈춘 보고서 0건"을 채점해 늘 떨어지게 했다 |
| 운에 달린 거짓 OK (L12) | 같은 밤을 여러 번 돌리자 다시 보낸 배치가 어떤 때는 거짓 OK를 받고 어떤 때는 제대로 저장됐다. 쿼럼 실패가 기록되기 전에 재시도가 기다리고 있어야만 거짓 OK가 난다 | 남은 두 서버의 `STOP FETCHES`로 실패 판정을 미루고, `system.processes`의 `QuorumParts`로 재시도가 기다리는 것을 확인한 뒤 푼다. 고친 뒤 39번 모두 같았다 |
| 실패한 쿼럼 파트가 남긴 틈 (L12) | `OPTIMIZE FINAL`이 `parts that are still not present`로 1분 넘게 거절되기도 했다 | 머지에 기대지 않는다. 옛 사본은 mutation이 파트를 다시 써서 생기게 한다 |
| 백업 도중의 크래시 (L13) | 작은 백업은 0.1초면 끝나 중간에 죽일 수 없다 | `max_backup_bandwidth=2000`으로 늦추고 `data` 폴더가 생기면 SIGKILL을 보낸다. `.backup`이 없는지 확인한다 |
| 머지에 따라 달라지는 증분 크기 (L13) | 머지된 파트는 다음 증분에 통째로 다시 들어간다 | 11월과 12월을 파티션으로 나눠 큰 파트를 건드리지 않게 하고, 한도는 머지가 가장 나쁘게 겹친 경우의 추정치(약 150 MB) 위에 둔다 |
| 눈먼 대시보드 (L8) | 대시보드의 질문이 모두 시간 초과였는데 "틀린 답 0개"로 통과했다. 측정용 계정이 학습자에게 건 읽기 제한을 물려받았다 | 그 계정에는 제한을 0으로 명시하고, 답이 20개보다 적으면 랩 오류로 끝낸다 |
| 놓친 것이 없는 재시작 (L8) | Keeper 리더가 멈추면 5~7초 동안 INSERT가 없어, 돌아온 서버가 따라잡을 것이 없다. 기다리지 않는 오답이 운으로 통과할 수 있다 | `startup_scripts`에서 fetch를 멈추고, 배치 두 개를 놓칠 때까지 포트를 열지 않는다 |
| 복사 제한이 새는 길 (L8) | `max_network_bandwidth_for_user`로 복사를 늦추려 했지만 샤드마다 로컬 테이블에서 복사하면 0.6초에 끝났다 | `max_execution_speed`(쿼리당 초당 10만 행)로 바꿨다. 가장 빠른 오답도 15초가 걸린다 |
| 떠난 definer와 도착 중인 INSERT (L14) | 뷰의 definer를 바꾸자마자 옛 계정을 지우면 진행 중이던 INSERT가 거절된다(쉬지 않고 넣을 때 14,006건 중 103건). 정답도 운 나쁘게 떨어질 수 있다 | 정답은 계정을 맨 끝에 지운다. quest는 그 순간의 거절만 오류 코드로 가려 최대 2건 용서하고 장부도 맞춘다 |
| 남는 권한과 정책 (L14) | GRANT와 row policy는 테이블을 지워도 이름으로 남아 다른 레벨의 `studio.game_events`를 가릴 수 있다 | L14는 `game` 데이터베이스를 따로 쓴다 |
| 몇 시간이 걸리는 일 (L15) | 첫 적재 도중의 변경이나 동기화 중단은 몇 시간이 지나야 문제가 된다. 실제 시계로는 넉넉한 overlap이 모두 가려 준다 | MySQL 세션마다 `SET timestamp`로 가상 시계를 쓴다. 기계 속도와 무관하고 숫자가 매번 같다 |
| 갓 채운 테이블의 통계 (L15) | MySQL이 200,000행 테이블을 작다고 보고 인덱스를 쓰지 않아, 정답도 매번 전체를 읽었다 | 채운 뒤 `ANALYZE TABLE` |
| 아직 그룹에 들어오지 못한 소비자 (L16) | 커밋을 막는 ACL이 그룹 참가까지 막아 블록이 두 번 오는 일이 없었다 | 모든 소비자가 한 번 커밋한 뒤에 막고, "All commit attempts failed"를 본 뒤 죽인다 |
| 두 뷰 사이에 시작된 블록 (L16) | 정답이 수백 번에 한 번 떨어졌다. Kafka 테이블은 첫 뷰가 생기면 읽기 시작하고, 블록은 시작할 때 있던 뷰에만 간다. 둘째 뷰가 받을 메시지가 커밋된 채 사라졌다 | 학습자 파일을 실행한 뒤, 토픽이 비어 있을 때 `SYSTEM CANCEL ALL BACKGROUND`로 그 블록을 끝낸다 |
| 최악의 순간으로 잰 지연 (L16) | 바쁜 실행기가 한 번 멈추면 정답도 떨어질 수 있다 | 5초 넘게 뒤처진 시간의 비율로 잰다(기본값 24%, 1초 flush 0%) |
| 놓지 않는 테이블 (L17) | 로더가 포기한 quorum INSERT가 서버에서 최대 10분 기다리며 지운 테이블을 잡고 있어, 옳은 `UNDROP`도 45초를 넘겼다. 가끔만 일어났고 통과 표시에 가려 있었다 | 로더의 INSERT에 `insert_quorum_timeout`을 로더가 기다리는 시간보다 짧게(7초) 준다 |
| 너무 빠른 복사 (L17) | 새 서버가 0.1초면 다 받아서, 계정을 먼저 만든 오답이 드러나지 않는다 | 새 서버의 `max_replicated_fetches_network_bandwidth_for_server`를 테이블 크기의 1/8로 두어 8초 걸리게 한다 |
| 남의 프로세스 | pid 파일이 낡으면 같은 번호를 쓰는 다른 프로그램을 죽일 수 있다 | 명령줄에 랩의 설정 파일 경로가 있을 때만 신호를 보낸다(테스트 있음) |

## 5. 26.8에서 실측한 동작 {#5}

가이드가 기대는 사실이다. 버전을 올릴 때 다시 잰다.

| 주제 | 결과 |
|---|---|
| 기본값 | `async_insert=1`, `wait_for_async_insert=1`, `deduplicate_insert=enable`, `parts_to_delay_insert=1000`, `parts_to_throw_insert=3000` |
| 한 행씩 INSERT 500번 | sync 1.0초에 파트 약 500개. async는 클라이언트 하나면 31.4초, 50개면 2.9초. 한 INSERT로 500행은 0.008초에 파트 1개 |
| SIGKILL 후 | 응답을 기다린 INSERT(sync, async)는 유실 0행. `wait_for_async_insert=0`은 성공 응답을 받은 13,200행 유실 |
| 중복 제거 | 일반 MergeTree는 `non_replicated_deduplication_window`가 0이라 재시도가 그대로 쌓인다. 켜면 sync와 async 모두 막힌다. `async_insert_deduplicate`는 0으로 보이지만 `deduplicate_insert`가 덮어쓴다 |
| 중복 제거가 놓치는 것 | 같은 행을 다르게 나눈 배치, 순서를 바꾼 배치(토큰이 없을 때), 창이 지나간 배치 |

| 정렬 키(1천만 행) | 구매 차트가 읽는 행: 시간순 234만, `(event_type, event_time)` 36만. 플레이어 조회: 약 1,000만 대 projection 1.6만 |
| 압축 | 값이 모두 다른 `event_id`(차례로 증가)보다 값이 10만 개뿐인 `player_id`(뒤섞임)가 더 크다. 이웃한 값이 비슷한지가 중요하다 |
| `ReplacingMergeTree` | 버전 컬럼이 없으면 늦게 넣은 행이 이긴다. 파티션이 다르면 머지 후에도 옛 행이 남는다. `FINAL`은 파티션이 달라도 옳게 읽는다 |
| Materialized View와 재시도 | 원본 테이블에만 창이 있으면 원본은 그대로인데 집계만 두 배가 된다. 대상 테이블에도 창을 두면 막히고, 합계가 같은 서로 다른 배치는 둘 다 집계된다 |

| 복제와 응답 | 기본값(`insert_quorum=0`)은 한 서버에만 있어도 OK다. 전송이 멈춘 사이 서버가 사라지면 그 배치는 없어진다. `insert_quorum=2`는 두 번째 사본이 생긴 뒤에 OK를 준다 |
| Keeper 과반 상실 | 조회는 된다. INSERT는 재시도하느라 40초 넘게 답이 없고, `insert_keeper_max_retries=0`이면 몇 초 안에 거절된다(`TABLE_IS_READ_ONLY`) |
| 거짓 OK | `insert_quorum=2`인 INSERT를 받은 서버가 두 번째 사본이 생기기 전에 죽고, 같은 배치를 다른 서버에 다시 보내면: 몇 초 동안 `Unknown quorum status`, 그 뒤에는 **OK인데 어느 테이블에도 행이 없다.** sync와 async 모두 같았다. 죽은 서버가 디스크째 돌아오면 그 파트는 `detached/noquorum_...`으로 치워진다. 폴더 이름에서 `noquorum_`을 떼고 `ATTACH PART`를 하면 세 서버에 되살아난다. `insert_quorum_parallel=0`은 거짓 OK 대신 그 서버가 돌아올 때까지 모든 INSERT를 거절했다 |

| 샤딩 키(300만 행, 샤드 3개) | 월: 한 샤드에 100%. 이벤트 종류의 해시: 85%. 플랫폼의 해시: 67%. 플레이어의 해시, 날짜, `rand()`: 33~34% |
| 분산 서브쿼리 | `rand()`로 나눈 뒤 `IN (SELECT ... FROM 로컬 테이블)`은 오류 없이 3,397명 중 약 1,300명만 센다. 플레이어 해시로 나누면 같은 쿼리가 맞는다. `GLOBAL` 없이 분산 테이블을 넣으면 거절된다(`distributed_product_mode = 'deny'`) |
| 분산 INSERT | 기본(background)은 OK 직후에 조회하면 다른 샤드의 행이 빠져 있다. foreground는 샤드가 하나라도 꺼져 있으면 실패하고, 이때 켜져 있는 샤드에도 쓰지 않았다(연결 거부, 응답 없음 두 경우). 응답이 유실된 뒤의 재시도는 로컬 테이블에 중복 제거 창이 있고 샤딩 키가 결정적일 때만 한 번으로 남는다 |

| 쓰기가 막힌 서버의 지표 | 과반을 잃은 18초 동안 `ReadonlyReplica`는 5초 뒤 1이 되어 유지된다. `FailedInsertQuery`는 계속 0이다(INSERT가 실패하지 않고 기다린다). `ZooKeeperSession`은 15초쯤에 4초만 0이었다가 1로 돌아온다 |
| 밀리는 복제본의 지표 | `ReplicasMaxAbsoluteDelay`가 1초에 1씩 오르고, 따라잡으면 0이 된다. 평소에도 1~2까지는 오른다 |

| 압축(300만 행, 시간순) | 코덱 없음 52.5 MB. 시간에만 `Delta, ZSTD` 38.7, 셋 다 `ZSTD` 26.8, 시간 `Delta, ZSTD`와 글 `ZSTD` 22.3. 1초씩 느는 시간은 `Delta`로 행당 0.01바이트가 된다 |
| 가득 찬 디스크 | INSERT, 머지, mutation, `TRUNCATE`는 거절되거나 끝나지 않는다. `DROP TABLE ... SYNC`는 된다. `SYNC`가 없으면 8분(`database_atomic_delay_before_drop_table_sec=480`) 동안 공간이 돌아오지 않는다. `FREEZE`한 파트는 테이블이 버린 뒤에도 공간을 잡고 있다 |
| TTL | 조건이 없으면 구매도 지운다. TTL 때문에 하는 머지는 4시간(`merge_with_ttl_timeout=14400`)에 한 번이라, 기한이 지난 행도 한동안 보인다 |

| JOIN의 두 쪽 | 큰 테이블을 오른쪽에 둬도 ClickHouse가 바꾼다(238 MB). 끄면(`query_plan_join_swap_table=false`) 771 MB다 |
| 디스크로 넘기기 | 기본값은 쓸 수 있는 메모리의 절반부터다(`max_bytes_ratio_before_external_group_by=0.5`). `DISTINCT`와, 그룹 하나의 상태는 넘기지 못한다 |
| 한도의 제약 | `MAX`는 0(무제한)을 막지 못하고 `READONLY`는 막는다. 쿼리 하나가 `max_memory_usage_for_user`를 올리면 그 사용자 전체의 한도가 오른다 |
| 동시 실행 제한 | `max_concurrent_queries_for_user`는 바로 거절하고, workload의 `max_concurrent_queries`는 줄을 세운다 |
| 막힌 mutation | 뒤의 `UPDATE`, `DELETE`, `DELETE FROM`, `DROP COLUMN`, `MODIFY COLUMN`이 기다린다. `INSERT`, `SELECT`, `ADD COLUMN`은 된다. 재시작해도 남고, mutation 버전이 다른 파트끼리는 머지되지 않는다 |
| `KILL MUTATION` 뒤의 대기 | 복제 테이블은 재시도 간격이 그대로 남는다. 150초 실패한 뒤 KILL하면 130초, `SYSTEM RESTART REPLICA`를 하면 1초 만에 뒤의 삭제가 끝났다. 일반 테이블은 바로 이어진다 |
| Keeper에서 지워진 복제본 | 디스크째 돌아오면 읽기 전용(`No node`)이고 재시작으로는 낫지 않는다. `SYSTEM RESTORE REPLICA`로 바로 낫지만, 그 서버에만 있던 파트는 옛 사본들과 함께 `detached/`에 남는다 |
| 아무도 갖지 않은 파트 | 복제본을 지우면 다른 서버들이 찾기를 포기하고 빈 파트를 넣는다. 큐는 비고, 서버 로그의 `lost forever` 한 줄만 남는다 |
| `ATTACH PART` | `noquorum_`이 붙은 이름은 거절된다. 이미 있는 행도 그대로 두 번 들어간다. 새 파트로 치므로 앞서 끝난 DELETE가 적용되지 않는다 |
| `MATERIALIZE COLUMN` | `DEFAULT` 컬럼은 저장된 값을 그대로 둔다. `MATERIALIZED` 컬럼은 다시 계산한다 |
| `SYSTEM SYNC REPLICA` | 막힌 mutation 뒤에서는 끝나지 않는다(10초에서 끊음). `LIGHTWEIGHT`는 바로 돌아온다 |
| 백업 이름과 완료 | 같은 이름은 `BACKUP_ALREADY_EXISTS`로 거절된다. `.backup`은 마지막에 쓰이고, 없으면 `BACKUP_NOT_FOUND`다 |
| 증분 백업 | 최신 것 하나만 `RESTORE`하면 base를 스스로 읽는다. base가 없으면 실패하고 아무것도 남기지 않는다 |
| `RESTORE`와 Materialized View | 파트를 붙일 뿐이라 뷰가 돌지 않는다. 데이터베이스째 복구하면 합계도 맞다 |
| INSERT 중의 백업 | 20번 중 11번은 합계가 원본보다 1~3배치 모자랐다. 테이블을 차례로 읽기 때문이다 |
| `UNDROP` | `DROP TABLE ... ON CLUSTER` 뒤에는 된다. `DROP DATABASE` 뒤에는 `SYNC`가 없어도, 데이터베이스를 다시 만들어도 실패했다 |
| `RESTORE ... ON CLUSTER` | 끝난 직후 요청한 서버의 행이 0개일 수 있다(약 600 MB에서). `SYSTEM SYNC REPLICA`로 기다린다. 서버마다 따로 하면 두 번째부터 `CANNOT_RESTORE_TABLE`이고, `allow_non_empty_tables=1`로 밀어붙이면 세 배가 된다 |

| `ON CLUSTER`, 서버 하나 부재 | 기본 180초 뒤 `TIMEOUT_EXCEEDED`. 켜진 서버에는 이미 적용됐고, 꺼진 서버는 돌아온 뒤 몇 초 안에 실행한다 |
| 모르는 필드 | `input_format_skip_unknown_fields=1`이 기본값이다. 컬럼이 없는 테이블에 JSONEachRow로 넣으면 OK이고 필드는 사라진다 |
| 재시작이 필요한 설정 | `system.server_settings`의 `value`는 파일의 값이다. `max_replicated_fetches_network_bandwidth_for_server`는 새 값이 보여도 20 MB를 0.08초에 받았고, 재시작 뒤에는 3.7초였다 |
| 정상 종료와 INSERT(quorum 2) | Keeper 리더가 멈추면 5~7초, 팔로워면 최대 1.5초 기다린다 |
| `/replicas_status` | 3,000행 뒤처진 서버도 `Ok.`다. 기본 한도는 300초(문서) |
| 레이아웃 전환과 재시도 | 같은 배치가 샤드 2개일 때와 3개일 때 다르게 나뉘어 중복 제거가 안 된다(2,000행이 4,000행) |
| 뷰의 definer | definer인 사용자의 `DROP USER`는 거절된다(`HAVE_DEPENDENT_OBJECTS`). `REVOKE`와 `DROP ROLE`은 통과하고 다음 INSERT부터 거절된다 |
| definer 없는 Materialized View | INSERT하는 계정에 원본 컬럼의 SELECT가 필요하다. 거절된 INSERT의 행은 원본에 남고 집계에는 없다 |
| 열린 연결 | 비밀번호 변경, `HOST NONE`, 나중에 건 `VALID UNTIL`, `KILL QUERY` 뒤에도 계속된다. `DROP USER`는 끊는다 |
| row policy | 정책이 없는 사용자는 모든 행을 본다. permissive끼리는 OR다. `SQL SECURITY DEFINER` 뷰에는 definer의 정책이 적용된다 |
| 감사 | `query_log.columns`는 `SELECT *`와 필터도 잡는다. definer 뷰로 읽으면 뷰의 컬럼만 남는다 |

| MySQL로 넘어가는 조건 | 컬럼 그대로의 비교, `IN` 목록, `IS NULL`, 스칼라 서브쿼리 값은 넘어간다. 함수나 계산, `count()`, `ORDER BY ... LIMIT`은 전체를 읽는다 |
| `DELETE ... NOT IN (SELECT id FROM MySQL 테이블)` | 파트 1개에 3번, 3개에 9번 전체 ID를 읽는다 |
| 말없이 바뀌는 타입 | UInt32를 Int32로 받으면 음수, Decimal을 Float64로 받으면 합계 오차, NULL은 기본값(1970)이 된다. DATETIME은 서버 시간대로 읽힌다 |
| 도중에 끊긴 `INSERT SELECT` | 200만 행을 읽다 끊으면 기본 설정에서는 0행, 블록을 100,000행으로 줄이면 523,272행이 남았다 |
| Kafka 엔진의 전달 | 블록을 쓴 뒤 커밋 전에 죽으면 그 블록이 새 메시지와 합쳐져 다시 온다. 중복 제거 창은 막지 못한다 |
| 깨진 메시지 | 기본값은 첫 메시지에서 영원히 멈춘다. `kafka_skip_broken_messages=1`도 2,000개를 모두 건너뛰고 `system.errors`의 숫자만 오른다 |
| Kafka 테이블에 뷰 여러 개 | 메시지가 있는 토픽에 뷰 둘을 이어서 만들면 25번 중 1번, 1초 띄우면 4번 모두 첫 블록이 둘째 뷰에 가지 않았다. `SYSTEM STOP`과 `SYSTEM START`로 감싸면 16번 모두 온전했다 |
| 뷰 하나의 실패 | 같은 블록을 계속 다시 읽어 다른 뷰의 테이블에 쌓인다(32초에 1,000행이 12,000행) |
| Kafka 오프셋 | 같은 그룹으로 테이블을 다시 만들면 이어서 읽는다. `DROP` 뒤에도 세션이 끝날 때까지 그룹이 살아 있어 리셋이 거절되고, 그 도구는 실패해도 종료 코드가 0이다 |
| `EXCHANGE TABLES`와 뷰 | 떠 있는 뷰는 원래 테이블에 계속 쓰고, 재시작 뒤에는 이름으로 찾는다 |

| `UNDROP`과 복제 테이블 | `SYNC` 없이 지운 뒤에는 Keeper의 기록이 남아 같은 경로의 `CREATE`와 `RESTORE`가 `REPLICA_ALREADY_EXISTS`로 거절된다. `UNDROP`은 서버마다 0.1초였고, 지우기 전에 저장된 배치를 다시 보내도 중복이 없었다 |
| `UNDROP`과 진행 중인 INSERT | quorum을 기다리는 INSERT가 끝날 때까지 돌아오지 않는다. `KILL QUERY` 직후, 또는 `insert_quorum_timeout=5000`이면 3초 뒤 돌아왔다 |
| 인자 없는 `ReplicatedMergeTree` | 경로에 UUID가 들어간다. 새 서버에서 `CREATE ... IF NOT EXISTS ON CLUSTER`를 다시 하면 오류 없이 혼자만의 빈 테이블이 된다 |
| 무작위 UUID | 글로 36.1바이트, `ZSTD`로 18.8, `UUID` 타입으로 16.1 |
| 사본 2개, quorum 2, 서버 하나 상실 | 8번 중 7번은 첫 배치가 `Unknown quorum status`에 갇혀, 새 서버가 온 뒤에도 적재가 이어지지 않았다 |

## 6. 아직 정하지 않았거나 확인하지 않은 것

- **돌려 본 곳:** 17개 레벨 모두 GitHub Actions(x86-64, Linux)에서 정답과 오답이 예상대로 갈렸다(2026-12-26, 변형 약 200개). 8 GB Apple Silicon Mac에서는 L1~L7과 L9를 직접 돌려 봤고, 그 위의 Linux(arm64) 컨테이너에서는 L1~L5를 돌려 봤다. **L8과 L10~L17은 Mac에서 끝까지 검증하지 않았다.** 특히 L15의 MySQL과 L16의 Kafka는 macOS에서 띄워 본 적이 없다. Codespaces(dev container)에서는 아무 레벨도 돌려 보지 않았다.
- **거짓 OK의 원인:** 알려진 버그다([#136103](https://github.com/ClickHouse/ClickHouse/issues/136103)). 과반 표시가 지워진 것을 성공으로 읽어서, 중복으로 걸러진 재시도가 OK를 받는다. 수정([#141536](https://github.com/ClickHouse/ClickHouse/pull/141536))은 2026-12-16에 개발판에 들어갔고, 26.8로 옮겨졌다는 표시는 찾지 못했다. 버전을 올리면 L6 가이드를 다시 재고, 이 버그로 밤을 만드는 L12의 보스전도 바꿔야 한다. L6은 이 순간을 피해서 장애를 내고, 가이드에서만 설명한다.
- **Kubernetes:** 17개 레벨에 넣지 않았다. ClickHouse 공식 operator와 Altinity operator는 이름과 CRD만 확인했고 써 보지 않았다.
- **문서 사이트:** 아직 없다. `quest show`는 저장소의 `docs/`를 가리키고, 공개한 뒤 `internal/quest/brief.go`의 `guideSite`를 채우면 웹 주소로 바뀐다. 공개용 워크플로(`docs.yml`)도 그때 옮긴다.
- **영어 설계 문서:** 한국어판만 있다.
- **참고 구현의 위치:** Kafka Quest처럼 `solutions` 브랜치에만 있고 `main`은 그 폴더를 무시한다. 정답까지 바꾸는 PR은 `solutions-pr/<브랜치>`에 정답을 올리고, 합쳐질 때 워크플로가 `solutions`로 옮긴다.
