# What a queued write's answer leaves

Written by TestWriteOutcomes (`UPDATE_WRITE_OUTCOMES=1 go test ./internal/pimsync -run TestWriteOutcomes`).
It records what happens today, faults included, not what should happen.

- **Answer**: what the server did with the write; answers with the same outcome share a line. "Lost" is a write
  the server did whose reply never came, "unreadable" one whose reply is no reply of that server, "cut" one
  whose reply broke off. A number is a status given to every write (or to what the text names).
- **Sent**: the requests of the replay, without the sync that follows it.
- **Queue**: the rows left, with the version they are written on and the error kept.
- **Copy here**: each object: which edits it has (mine: the queued one; later: one made here while it was being sent;
  theirs: another client's), and whether its ETag is the server's.
- **Told**: events, activity entries, warnings in the log, and whether the people index was linked again.
- **In the end**: after two whole passes, two hours later, with a server that is well.

## CalDAV event: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT | – | gone | kept.changed; calendar.refused refused “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version | First: mine, no version | replay ended | here First: mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| 412 | PUT | – | gone | kept.changed; calendar.refused changed “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| the server has one there | PUT | – | gone | kept.changed; calendar.refused changed “Mine” without an ID; activity: refused ×1; log: event change refused | here First: theirs, server's version; server theirs |
| taken, edited here meanwhile | PUT | put queued, server's version | First: mine+later, server's version | calendar.changed | here First: mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT | – | gone | calendar.changed; kept.changed; calendar.refused refused “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | First: mine+later, no version | calendar.changed; log: pim change not written | here First: mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine+later, no version | calendar.changed; log: pim change not written | here First: mine, server's version; server mine |
| taken, deleted here meanwhile | PUT | – | gone | calendar.changed | here First: mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | – | gone | calendar.changed; log: pim change not written | here First: mine, server's version; server mine |

## CalDAV event: create, the server names it and sends no ETag

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PUT, GET | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| taken, edited here meanwhile | PUT, GET | put queued, server's version | First: mine+later, server's version | calendar.changed | here First: mine+later, server's version; server mine+later |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| lost, listed here, sent again | PUT | – | gone | kept.changed; calendar.refused changed “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server mine |
| taken, then the read: 401 | PUT, GET | put queued, no version | First: mine, no version | replay ended | here First: mine, server's version; server mine |
| taken, then the read: 403 | PUT, GET | put failed after 1, no version (davx: GET URL: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here First: mine, server's version; server mine; queue put failed after 1, no version (davx: GET URL: STATUS) |
| taken, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, no version (davx: GET URL: STATUS) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| taken, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, no version (davx: GET URL: Get "URL": no route to host) | First: mine, no version | log: pim change not written | here First: mine, server's version; server mine |
| taken, then the read: unreadable | PUT, GET | – | First: as before, server's version | – | here First: as before, server's version; server mine |
| taken, then the read: 404 | PUT, GET | – | gone | kept.changed; calendar.changed | here First: mine, server's version; server mine |

## CalDAV event: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | First: mine, server's version | replay ended | here First: mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| 412 | PUT, GET, PUT, GET, PUT, GET, PUT | – | First: mine, server's version; will list again | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here First: mine, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | First: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here First: mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | First: mine, server's version | kept.changed; log: pim change not written ×5 | here First: mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| another field changed elsewhere; 412, then the second write: unreadable | PUT, GET, PUT | – | First: mine+theirs, server's version | activity: refused ×1 | here First: mine+theirs, server's version; server mine+theirs |
| the same field changed elsewhere | PUT, GET | – | First: theirs, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here First: theirs, server's version; server theirs |
| deleted elsewhere | PUT, GET | – | gone | kept.changed; calendar.refused deleted “Mine” without an ID; activity: refused ×1 | here gone; server gone |
| 412, then the read: 401 | PUT, GET | put queued, old version | First: mine, old version | activity: refused ×1; replay ended | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the read: 403 | PUT, GET | put failed after 1, old version (davx: GET URL: STATUS) | First: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here First: theirs, server's version; server theirs; queue put failed after 1, old version (davx: GET URL: STATUS) |
| 412, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: STATUS) | First: mine, old version | activity: refused ×1; log: pim change not written | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: Get "URL": no route to host) | First: mine, old version | activity: refused ×1; log: pim change not written | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreadable | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here First: as before, server's version; server theirs |
| 412, then the second write: 401 | PUT, GET, PUT | put queued, old version | First: mine, old version | activity: refused ×1; replay ended | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 403 | PUT, GET, PUT | put failed after 1, old version (davx: PUT URL: STATUS) | First: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here First: theirs, server's version; server theirs; queue put failed after 1, old version (davx: PUT URL: STATUS) |
| 412, then the second write: 500 | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: STATUS) | First: mine, old version | activity: refused ×1; log: pim change not written | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: unreachable | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": no route to host) | First: mine, old version | activity: refused ×1; log: pim change not written | here First: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 412 | PUT, GET, PUT, GET, PUT, GET, PUT | – | First: mine, old version; will list again | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here First: theirs, server's version; server theirs |
| 412, then the second write: lost | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, old version | activity: refused ×1; log: pim change not written | here First: mine+theirs, server's version; server mine+theirs |
| 412, edited here meanwhile | PUT, GET, PUT | – | First: mine+theirs, server's version | calendar.changed; activity: refused ×1 | here First: mine+theirs, server's version; server mine+theirs |
| taken, edited here meanwhile | PUT | put queued, server's version | First: mine+later, server's version | calendar.changed | here First: mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT, GET | – | First: as before, server's version | calendar.changed; kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | First: mine+later, server's version | calendar.changed; log: pim change not written | here First: mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine+later, old version | calendar.changed; log: pim change not written | here First: mine, server's version; server mine |
| taken, deleted here meanwhile | PUT | delete queued, old version | gone | calendar.changed | here First: mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF); delete queued, old version | gone | calendar.changed; log: pim change not written | here First: mine, server's version; server mine |
| nothing to send: no such object here | – | – | gone | – | here gone; server as before |
| service off | – | put queued, server's version | First: mine, server's version | – | here First: mine, server's version; server as before; queue put queued, server's version |
| a kind no replay knows | – | tasks.patch queued after 1, again in 1m0s (pimsync: no replay for "tasks.patch") | First: mine, server's version | log: pim change not written | here First: mine, server's version; server as before; queue tasks.patch queued after 2, again in 5m0s (pimsync: no replay for "tasks.patch") |
| no home found: 401 | PROPFIND | put queued, server's version | First: mine, server's version | replay ended | here First: mine, server's version; server mine |
| no home found: 403 | PROPFIND | put failed after 1, server's version (discover the caldav home: davx: PROPFIND URL: STATUS) | First: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here First: mine, server's version; server as before; queue put failed after 1, server's version (discover the caldav home: davx: PROPFIND URL: STATUS) |
| no home found: 500 | PROPFIND | put queued after 1, again in 1m0s, server's version (discover the caldav home: davx: PROPFIND URL: STATUS) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| no home found: unreachable | PROPFIND | put queued after 1, again in 1m0s, server's version (discover the caldav home: davx: PROPFIND URL: Propfind "URL": no route to host) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| no home found: 404 | PROPFIND | put queued after 1, again in 1m0s, server's version (discover the caldav home: davx: not found: URL) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |

## CalDAV event: edit, the server sends no ETag

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PUT, GET | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| taken, edited here meanwhile | PUT, GET | put queued, server's version | First: mine+later, server's version | calendar.changed | here First: mine+later, server's version; server mine+later |
| taken, then the read: 401 | PUT, GET | put queued, old version | First: mine, old version | replay ended | here First: mine, server's version; server mine |
| taken, then the read: 403 | PUT, GET | put failed after 1, old version (davx: GET URL: STATUS) | First: mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here First: mine, server's version; server mine; queue put failed after 1, old version (davx: GET URL: STATUS) |
| taken, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: STATUS) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| taken, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: Get "URL": no route to host) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| taken, then the read: unreadable | PUT, GET | – | First: as before, server's version | – | here First: as before, server's version; server mine |
| taken, then the read: 404 | PUT, GET | – | gone | kept.changed; calendar.changed | here First: mine, server's version; server mine |
| another field changed elsewhere | PUT, GET, PUT, GET | – | First: mine+theirs, server's version | activity: refused ×1 | here First: mine+theirs, server's version; server mine+theirs |

## CalDAV event: undo of an edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | First: mine, server's version | replay ended | here First: mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| 412 | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | First: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here First: mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | First: mine, server's version | kept.changed; log: pim change not written ×5 | here First: mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| another field changed elsewhere | PUT, GET | – | First: theirs, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1; log: event change refused | here First: theirs, server's version; server theirs |
| deleted elsewhere | PUT, GET | – | First: mine, a version the server lacks; will list again | kept.changed; calendar.refused changed “Mine”; activity: refused ×1; log: event change refused | here gone; server gone |

## CalDAV event: undo of a delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | First: as before, server's version | – | here First: as before, server's version; server as before |
| 400; 403; 409; 413; 429 | PUT | – | gone | kept.changed; calendar.refused refused “Planning” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version | First: as before, no version | replay ended | here First: as before, server's version; server as before |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| 412 | PUT | – | gone | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF) | First: as before, no version | log: pim change not written | here First: as before, server's version; server as before |
| the server has one there | PUT | – | gone | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1; log: event change refused | here First: theirs, server's version; server theirs |

## CalDAV event: answer to an invitation

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | First: mine, server's version | – | here First: mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused refused “Planning”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | First: mine, server's version | replay ended | here First: mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| 412 | PUT, GET | – | First: as before, server's version | kept.changed; calendar.refused changed “Planning”; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | First: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here First: mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | First: mine, server's version | kept.changed; log: pim change not written ×5 | here First: mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | First: mine, server's version | log: pim change not written | here First: mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | First: mine, old version | log: pim change not written | here First: mine, server's version; server mine |
| another field changed elsewhere | PUT, GET | – | First: theirs, server's version | kept.changed; calendar.refused changed “Planning”; activity: refused ×1; log: event change refused | here First: theirs, server's version; server theirs |
| deleted elsewhere | PUT, GET | – | First: mine, a version the server lacks; will list again | kept.changed; calendar.refused changed “Planning”; activity: refused ×1; log: event change refused | here gone; server gone |

## CalDAV event: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; deleted elsewhere | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 413; 429 | DELETE | – | gone; will list again | kept.changed; calendar.refused refused “Planning” without an ID; activity: refused ×1 | here First: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | delete queued, server's version | gone | replay ended | here gone; server gone |
| 404; 410 | DELETE | – | gone | – | here gone; server as before |
| 412 | DELETE | – | gone; will list again | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1 | here First: as before, server's version; server as before |
| 500; 503; 507 | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: STATUS) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×5 | delete failed after 5, server's version (davx: DELETE URL: STATUS) | gone | kept.changed; log: pim change not written ×5 | here gone; server as before; queue delete failed after 5, server's version (davx: DELETE URL: STATUS) |
| unreachable | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| cut | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| another field changed elsewhere | DELETE | – | gone; will list again | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1 | here First: theirs, server's version; server theirs |

## CalDAV event: move to another calendar

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; deleted elsewhere | PUT, DELETE | – | Second: as before, server's version | – | here Second: as before, server's version; server as before |
| 400; 403; 409; 413; 429 | PUT | – | gone; will list again | kept.changed; calendar.refused refused “Planning” without an ID; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version; delete queued, server's version | Second: as before, no version | replay ended | here Second: as before, server's version; server as before |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| 412 | PUT | – | gone; will list again | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1; log: event change refused | here First: as before, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone; will list again | kept.changed; calendar.refused refused “Planning” without an ID; activity: refused ×1; log: pim change not written; people linked | here First: as before, server's version; server as before; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone; will list again | kept.changed; calendar.refused refused “Planning” without an ID; log: pim change not written ×5; people linked | here First: as before, server's version; server as before; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF); delete queued, server's version | Second: as before, no version | log: pim change not written | here First: as before, server's version & Second: as before, server's version; server as before & as before |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF); delete queued, server's version | Second: as before, no version | log: pim change not written | here First: as before, server's version & Second: as before, server's version; server as before & as before |
| another field changed elsewhere | PUT, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1 | here First: theirs, server's version & Second: as before, server's version; server as before & theirs |
| moved, then the delete: 401 | PUT, DELETE | delete queued, server's version | Second: as before, server's version | replay ended | here Second: as before, server's version; server as before |
| moved, then the delete: 403 | PUT, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused refused “Planning” without an ID; activity: refused ×1 | here First: as before, server's version & Second: as before, server's version; server as before & as before |
| moved, then the delete: 404 | PUT, DELETE | – | Second: as before, server's version | – | here Second: as before, server's version; server as before & as before |
| moved, then the delete: 412 | PUT, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused changed “Planning” without an ID; activity: refused ×1 | here First: as before, server's version & Second: as before, server's version; server as before & as before |
| moved, then the delete: 503 | PUT, DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: STATUS) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |
| moved, then the delete: unreachable | PUT, DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": no route to host) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |
| moved, then the delete: lost | PUT, DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: Delete "URL": unexpected EOF) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |

## CardDAV contact: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | mine, server's version | – | here mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT | put failed after 1, no version (davx: PUT URL: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version | mine, no version | replay ended | here mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| 412 | PUT | put failed after 1, no version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: the object on the server is not the one expected) |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| the server has one there | PUT | put failed after 1, no version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here theirs, server's version; server theirs; queue put failed after 1, no version (davx: the object on the server is not the one expected) |
| taken, edited here meanwhile | PUT | put queued, server's version | mine+later, server's version | people.changed; people linked | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT | put failed after 1, no version (davx: PUT URL: STATUS) | gone | people.changed; kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: STATUS) |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | mine+later, no version | people.changed; log: pim change not written; people linked | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | mine+later, no version | people.changed; log: pim change not written; people linked | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| taken, deleted here meanwhile | PUT | – | gone | people.changed; people linked | here mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | – | gone | people.changed; log: pim change not written; people linked | here mine, server's version; server mine |

## CardDAV contact: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | mine, server's version | – | here mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT, GET | – | as before, server's version | kept.changed; people.refused refused “Ann Smith”; activity: refused ×1; people linked | here as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | mine, server's version | replay ended | here mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| 412 | PUT, GET, PUT, GET, PUT, GET, PUT | – | mine, server's version; will list again | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here mine, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | mine, server's version | kept.changed; log: pim change not written ×5 | here mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| another field changed elsewhere; 412, then the second write: unreadable | PUT, GET, PUT | – | mine+theirs, server's version | activity: refused ×1; people linked | here mine+theirs, server's version; server mine+theirs |
| the same field changed elsewhere | PUT, GET | – | theirs, server's version | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here theirs, server's version; server theirs |
| deleted elsewhere | PUT, GET | – | gone | kept.changed; people.refused deleted “Ann Smith” without an ID; activity: refused ×1; people linked | here gone; server gone |
| 412, then the read: 401 | PUT, GET | put queued, old version | mine, old version | activity: refused ×1; replay ended | here mine+theirs, server's version; server mine+theirs |
| 412, then the read: 403 | PUT, GET | put failed after 1, old version (davx: GET URL: STATUS) | mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here theirs, server's version; server theirs; queue put failed after 1, old version (davx: GET URL: STATUS) |
| 412, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: STATUS) | mine, old version | activity: refused ×1; log: pim change not written | here mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: Get "URL": no route to host) | mine, old version | activity: refused ×1; log: pim change not written | here mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreadable | PUT, GET | – | as before, server's version | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here as before, server's version; server theirs |
| 412, then the second write: 401 | PUT, GET, PUT | put queued, old version | mine, old version | activity: refused ×1; replay ended | here mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 403 | PUT, GET, PUT | put failed after 1, old version (davx: PUT URL: STATUS) | mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here theirs, server's version; server theirs; queue put failed after 1, old version (davx: PUT URL: STATUS) |
| 412, then the second write: 500 | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: STATUS) | mine, old version | activity: refused ×1; log: pim change not written | here mine+theirs, server's version; server mine+theirs |
| 412, then the second write: unreachable | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": no route to host) | mine, old version | activity: refused ×1; log: pim change not written | here mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 412 | PUT, GET, PUT, GET, PUT, GET, PUT | – | mine, old version; will list again | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here theirs, server's version; server theirs |
| 412, then the second write: lost | PUT, GET, PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine, old version | activity: refused ×1; log: pim change not written | here mine+theirs, server's version; server mine+theirs |
| 412, edited here meanwhile | PUT, GET, PUT | – | mine+theirs, server's version | people.changed; activity: refused ×1; people linked | here mine+theirs, server's version; server mine+theirs |
| taken, edited here meanwhile | PUT | put queued, server's version | mine+later, server's version | people.changed; people linked | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT, GET | – | as before, server's version | people.changed; kept.changed; people.refused refused “Ann Smith”; activity: refused ×1; people linked | here as before, server's version; server as before |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | mine+later, server's version | people.changed; log: pim change not written; people linked | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine+later, old version | people.changed; log: pim change not written; people linked | here mine, server's version; server mine |
| taken, deleted here meanwhile | PUT | delete queued, old version | gone | people.changed; people linked | here mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF); delete queued, old version | gone | people.changed; log: pim change not written; people linked | here mine, server's version; server mine |
| nothing to send: no such object here | – | – | gone | – | here gone; server as before |
| service off | – | put queued, server's version | mine, server's version | – | here mine, server's version; server as before; queue put queued, server's version |
| a kind no replay knows | – | tasks.patch queued after 1, again in 1m0s (pimsync: no replay for "tasks.patch") | mine, server's version | log: pim change not written | here mine, server's version; server as before; queue tasks.patch queued after 2, again in 5m0s (pimsync: no replay for "tasks.patch") |

## CardDAV contact: edit, the server sends no ETag

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PUT, GET | – | mine, server's version | people linked | here mine, server's version; server mine |
| taken, then the read: 401 | PUT, GET | put queued, old version | mine, old version | replay ended | here mine, server's version; server mine |
| taken, then the read: 403 | PUT, GET | put failed after 1, old version (davx: GET URL: STATUS) | mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server mine; queue put failed after 1, old version (davx: GET URL: STATUS) |
| taken, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: STATUS) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| taken, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: Get "URL": no route to host) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| taken, then the read: unreadable | PUT, GET | – | as before, server's version | people linked | here as before, server's version; server mine |
| taken, then the read: 404 | PUT, GET | – | gone | kept.changed; people linked | here mine, server's version; server mine |
| another field changed elsewhere | PUT, GET, PUT, GET | – | mine+theirs, server's version | activity: refused ×1; people linked | here mine+theirs, server's version; server mine+theirs |

## CardDAV contact: undo of an edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | mine, server's version | – | here mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT, GET | – | as before, server's version | kept.changed; people.refused refused “Ann Smith”; activity: refused ×1; people linked | here as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | mine, server's version | replay ended | here mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| 412 | PUT, GET | – | as before, server's version | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here as before, server's version; server as before |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | mine, server's version | kept.changed; log: pim change not written ×5 | here mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| another field changed elsewhere | PUT, GET | – | theirs, server's version | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here theirs, server's version; server theirs |
| deleted elsewhere | PUT, GET | – | mine, a version the server lacks; will list again | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here gone; server gone |

## CardDAV contact: undo of a delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | as before, server's version | – | here as before, server's version; server as before |
| 400; 403; 409; 413; 429 | PUT | – | as before, no version; will list again | kept.changed; people.refused refused “Ann Smith”; activity: refused ×1; people linked | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version | as before, no version | replay ended | here as before, server's version; server as before |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| 412 | PUT | – | as before, no version; will list again | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here gone; server gone |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF) | as before, no version | log: pim change not written | here as before, server's version; server as before |
| the server has one there | PUT | – | as before, no version; will list again | kept.changed; people.refused changed “Ann Smith”; activity: refused ×1; people linked | here theirs, server's version; server theirs |

## CardDAV contact: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; deleted elsewhere | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 412; 413; 429 | DELETE | – | gone; will list again | kept.changed; people.refused changed “Ann Smith” without an ID; activity: refused ×1 | here as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | delete queued, server's version | gone | replay ended | here gone; server gone |
| 404; 410 | DELETE | – | gone | – | here gone; server as before |
| 500; 503; 507 | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: STATUS) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×5 | delete failed after 5, server's version (davx: DELETE URL: STATUS) | gone | kept.changed; log: pim change not written ×5 | here gone; server as before; queue delete failed after 5, server's version (davx: DELETE URL: STATUS) |
| unreachable | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| cut | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| another field changed elsewhere | DELETE | – | gone; will list again | kept.changed; people.refused changed “Ann Smith” without an ID; activity: refused ×1 | here theirs, server's version; server theirs |

## CalDAV task: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | mine, server's version | – | here mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT | put failed after 1, no version (davx: PUT URL: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, no version | mine, no version | replay ended | here mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, no version (davx: not found: URL) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| 412 | PUT | put failed after 1, no version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: the object on the server is not the one expected) |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, no version (davx: PUT URL: STATUS) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": no route to host) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": context deadline exceeded) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| cut | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| the server has one there | PUT | put failed after 1, no version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here theirs, server's version; server theirs; queue put failed after 1, no version (davx: the object on the server is not the one expected) |
| taken, edited here meanwhile | PUT | put queued, server's version | mine+later, server's version | tasks.changed | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT | put failed after 1, no version (davx: PUT URL: STATUS) | gone | tasks.changed; kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: PUT URL: STATUS) |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: STATUS) | mine+later, no version | tasks.changed; log: pim change not written | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, no version (davx: PUT URL: Put "URL": unexpected EOF) | mine+later, no version | tasks.changed; log: pim change not written | here mine, server's version; server mine; queue put failed after 2, no version (davx: the object on the server is not the one expected) |
| taken, deleted here meanwhile | PUT | – | gone | tasks.changed | here mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | – | gone | tasks.changed; log: pim change not written | here mine, server's version; server mine |

## CalDAV task: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PUT | – | mine, server's version | – | here mine, server's version; server mine |
| 400; 403; 409; 413; 429 | PUT | put failed after 1, server's version (davx: PUT URL: STATUS) | mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PUT | put queued, server's version | mine, server's version | replay ended | here mine, server's version; server mine |
| 404; 410 | PUT | put queued after 1, again in 1m0s, server's version (davx: not found: URL) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| 412 | PUT | put failed after 1, server's version (davx: the object on the server is not the one expected) | mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server as before; queue put failed after 1, server's version (davx: the object on the server is not the one expected) |
| 500; 503; 507 | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PUT | put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) | mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: Put "URL": transport: gtasks: STATUS) |
| 503 five times | PUT ×5 | put failed after 5, server's version (davx: PUT URL: STATUS) | mine, server's version | kept.changed; log: pim change not written ×5 | here mine, server's version; server as before; queue put failed after 5, server's version (davx: PUT URL: STATUS) |
| unreachable | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": no route to host) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| timeout | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: Put "URL": context deadline exceeded) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| lost | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, old version (davx: the object on the server is not the one expected) |
| cut | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, old version (davx: the object on the server is not the one expected) |
| another field changed elsewhere | PUT | put failed after 1, old version (davx: the object on the server is not the one expected) | mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here theirs, server's version; server theirs; queue put failed after 1, old version (davx: the object on the server is not the one expected) |
| deleted elsewhere | PUT | put failed after 1, a version the server lacks (davx: the object on the server is not the one expected) | mine, a version the server lacks | kept.changed; activity: refused ×1; log: pim change not written | here gone; server gone; queue put failed after 1, a version the server lacks (davx: the object on the server is not the one expected) |
| taken, edited here meanwhile | PUT | put queued, server's version | mine+later, server's version | tasks.changed | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PUT | put failed after 1, server's version (davx: PUT URL: STATUS) | mine+later, server's version | tasks.changed; kept.changed; activity: refused ×1; log: pim change not written | here mine+later, server's version; server as before; queue put failed after 1, server's version (davx: PUT URL: STATUS) |
| 503, edited here meanwhile | PUT | put queued after 1, again in 1m0s, server's version (davx: PUT URL: STATUS) | mine+later, server's version | tasks.changed; log: pim change not written | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PUT | put queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | mine+later, old version | tasks.changed; log: pim change not written | here mine, server's version; server mine; queue put failed after 2, old version (davx: the object on the server is not the one expected) |
| taken, deleted here meanwhile | PUT | – | gone | tasks.changed | here mine, server's version; server mine |
| lost, deleted here meanwhile | PUT | delete queued after 1, again in 1m0s, old version (davx: PUT URL: Put "URL": unexpected EOF) | gone | tasks.changed; log: pim change not written | here mine, server's version; server mine; queue delete failed after 2, old version (davx: the object on the server is not the one expected) |
| nothing to send: no such object here | – | – | gone | – | here gone; server as before |
| service off | – | put queued, server's version | mine, server's version | – | here mine, server's version; server as before; queue put queued, server's version |
| a kind no replay knows | – | tasks.patch queued | mine, server's version | replay ended | here mine, server's version; server as before; queue tasks.patch queued |

## CalDAV task: edit, the server sends no ETag

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PUT, GET | – | mine, server's version | – | here mine, server's version; server mine |
| taken, then the read: 401 | PUT, GET | put queued, old version | mine, old version | replay ended | here mine, server's version; server mine; queue put failed after 1, old version (davx: the object on the server is not the one expected) |
| taken, then the read: 403 | PUT, GET | put failed after 1, old version (davx: GET URL: STATUS) | mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here mine, server's version; server mine; queue put failed after 1, old version (davx: GET URL: STATUS) |
| taken, then the read: 500 | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: STATUS) | mine, old version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, old version (davx: the object on the server is not the one expected) |
| taken, then the read: unreachable | PUT, GET | put queued after 1, again in 1m0s, old version (davx: GET URL: Get "URL": no route to host) | mine, old version | log: pim change not written | here mine, server's version; server mine; queue put failed after 2, old version (davx: the object on the server is not the one expected) |
| taken, then the read: unreadable | PUT, GET | – | as before, server's version | – | here as before, server's version; server mine |
| taken, then the read: 404 | PUT, GET | – | gone | kept.changed; calendar.changed | here mine, server's version; server mine |

## CalDAV task: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; deleted elsewhere | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 413; 429 | DELETE | delete failed after 1, server's version (davx: DELETE URL: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (davx: DELETE URL: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | delete queued, server's version | gone | replay ended | here gone; server gone |
| 404; 410 | DELETE | – | gone | – | here gone; server as before |
| 412 | DELETE | delete failed after 1, server's version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (davx: the object on the server is not the one expected) |
| 500; 503; 507 | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: STATUS) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (davx: DELETE URL: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×5 | delete failed after 5, server's version (davx: DELETE URL: STATUS) | gone | kept.changed; log: pim change not written ×5 | here gone; server as before; queue delete failed after 5, server's version (davx: DELETE URL: STATUS) |
| unreachable | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | delete queued after 1, again in 1m0s, server's version (davx: DELETE URL: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| cut | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: DELETE URL: unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| another field changed elsewhere | DELETE | delete failed after 1, old version (davx: the object on the server is not the one expected) | gone | kept.changed; activity: refused ×1; log: pim change not written | here theirs, server's version; server theirs; queue delete failed after 1, old version (davx: the object on the server is not the one expected) |

## Outlook event: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; lost, listed here, sent again | POST, GET | – | Calendar: mine, server's version | – | here Calendar: mine, server's version; server mine |
| 400; 403; 409; 413 | POST | – | gone | kept.changed; calendar.refused refused “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | put queued, no version | Calendar: mine, no version | replay ended | here Calendar: mine, server's version; server mine |
| 404 | POST | put queued after 1, again in 1m0s, no version (davx: not found: graph: not found:) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 410 | POST | put queued after 1, again in 1m0s, no version (graph: the delta link expired:) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 412 | POST | – | gone | kept.changed; calendar.refused changed “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 429 | POST ×4 | – | gone | kept.changed; calendar.refused refused “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 500; 503; 507 | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| a Google Tasks 403 from the transport | POST | put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | put failed after 5, no version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (graph: STATUS  :) |
| unreachable | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": no route to host) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| timeout | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": context deadline exceeded) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| lost | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| unreadable | POST | put queued after 1, again in 1m0s, no version (graph: created event: jsontext: invalid character '<' at start of value) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| cut | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: unexpected EOF) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, edited here meanwhile | POST, GET | put queued, server's version | Calendar: mine+later, server's version | calendar.changed | here Calendar: mine+later, server's version; server mine+later |
| 403, edited here meanwhile | POST | – | gone | calendar.changed; kept.changed; calendar.refused refused “Mine” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 503, edited here meanwhile | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Calendar: mine+later, no version | calendar.changed; log: pim change not written | here Calendar: mine+later, server's version; server mine+later |
| lost, edited here meanwhile | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF) | Calendar: mine+later, no version | calendar.changed; log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, deleted here meanwhile | POST, GET | – | gone | calendar.changed; replay ended | here Calendar: mine, server's version; server mine |
| lost, deleted here meanwhile | POST | – | gone | calendar.changed; log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 401 | POST, GET | put queued, no version | Calendar: mine, no version | replay ended | here Calendar: mine, server's version; server mine |
| taken, then the read: 403 | POST, GET | put failed after 1, no version (graph: STATUS  :) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here Calendar: mine, server's version; server mine; queue put failed after 1, no version (graph: STATUS  :) |
| taken, then the read: 500 | POST, GET | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreachable | POST, GET | put queued after 1, again in 1m0s, no version (graph: GET URL: Get "URL": no route to host) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreadable | POST, GET | put queued after 1, again in 1m0s, no version (graph: GET URL: jsontext: invalid character '<' at start of value) | Calendar: mine, no version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 404 | POST, GET | – | gone | kept.changed; calendar.changed | here Calendar: mine, server's version; server mine |

## Outlook event: create a series with a changed occurrence

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST, GET instances, PATCH, GET | – | Calendar: mine+occurrence, server's version | – | here Calendar: mine+occurrence, server's version; server mine+occurrence |
| created, then the occurrence: 401; created, then the occurrence: 403; created, then the occurrence: 404; created, then the occurrence: 412; created, then the occurrence: unreachable | POST, GET instances, PATCH, GET | – | Calendar: mine, server's version | log: graph occurrences not written | here Calendar: mine, server's version; server mine |
| created, then the occurrence: 503 | POST, GET instances, PATCH ×4, GET | – | Calendar: mine, server's version | log: graph occurrences not written | here Calendar: mine, server's version; server mine |
| created, then the occurrence: lost | POST, GET instances, PATCH, GET | – | Calendar: mine+occurrence, server's version | log: graph occurrences not written | here Calendar: mine+occurrence, server's version; server mine+occurrence |

## Outlook event: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PATCH, GET | – | Calendar: mine, server's version | – | here Calendar: mine, server's version; server mine |
| 400; 403; 409; 413 | PATCH, GET | – | Calendar: as before, server's version | kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PATCH | put queued, server's version | Calendar: mine, server's version | replay ended | here Calendar: mine, server's version; server mine |
| 404 | PATCH | put queued after 1, again in 1m0s, server's version (davx: not found: graph: not found:) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 410 | PATCH | put queued after 1, again in 1m0s, server's version (graph: the delta link expired:) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 412 | PATCH, GET, PATCH, GET, PATCH, GET, PATCH | – | Calendar: mine, server's version; will list again | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here Calendar: as before, server's version; server as before |
| 429 | PATCH ×4, GET | – | Calendar: as before, server's version | kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 500; 507 | PATCH | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 503 | PATCH ×4 | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PATCH | put failed after 1, server's version (graph: PATCH URL: Patch "URL": transport: gtasks: STATUS) | Calendar: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here Calendar: mine, server's version; server as before; queue put failed after 1, server's version (graph: PATCH URL: Patch "URL": transport: gtasks: STATUS) |
| 503 five times | PATCH ×20 | put failed after 5, server's version (graph: STATUS  :) | Calendar: mine, server's version | kept.changed; log: pim change not written ×5 | here Calendar: mine, server's version; server as before; queue put failed after 5, server's version (graph: STATUS  :) |
| unreachable | PATCH | put queued after 1, again in 1m0s, server's version (graph: PATCH URL: Patch "URL": no route to host) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| timeout | PATCH | put queued after 1, again in 1m0s, server's version (graph: PATCH URL: Patch "URL": context deadline exceeded) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| lost | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| cut | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: unexpected EOF) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| another field changed elsewhere; 412, then the second write: unreadable | PATCH, GET, PATCH, GET | – | Calendar: mine+theirs, server's version | activity: refused ×1 | here Calendar: mine+theirs, server's version; server mine+theirs |
| the same field changed elsewhere | PATCH, GET | – | Calendar: theirs, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here Calendar: theirs, server's version; server theirs |
| deleted elsewhere | PATCH | put queued after 1, again in 1m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) | Calendar: mine, a version the server lacks | log: pim change not written | here Calendar: mine, a version the server lacks; server gone; queue put queued after 2, again in 5m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) |
| 412, then the read: 401 | PATCH, GET | put queued, old version | Calendar: mine, old version | activity: refused ×1; replay ended | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the read: 403 | PATCH, GET | put failed after 1, old version (graph: STATUS  :) | Calendar: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here Calendar: theirs, server's version; server theirs; queue put failed after 1, old version (graph: STATUS  :) |
| 412, then the read: 500 | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreachable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: Get "URL": no route to host) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the read: unreadable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: jsontext: invalid character '<' at start of value) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 401 | PATCH, GET, PATCH | put queued, old version | Calendar: mine, old version | activity: refused ×1; replay ended | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 403 | PATCH, GET, PATCH | put failed after 1, old version (graph: STATUS  :) | Calendar: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here Calendar: theirs, server's version; server theirs; queue put failed after 1, old version (graph: STATUS  :) |
| 412, then the second write: 500 | PATCH, GET, PATCH | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: unreachable | PATCH, GET, PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": no route to host) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, then the second write: 412 | PATCH, GET, PATCH, GET, PATCH, GET, PATCH | – | Calendar: mine, old version; will list again | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here Calendar: theirs, server's version; server theirs |
| 412, then the second write: lost | PATCH, GET, PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Calendar: mine, old version | activity: refused ×1; log: pim change not written | here Calendar: mine+theirs, server's version; server mine+theirs |
| 412, edited here meanwhile | PATCH, GET, PATCH, GET | – | Calendar: mine+theirs, server's version | calendar.changed; activity: refused ×1 | here Calendar: mine+theirs, server's version; server mine+theirs |
| taken, edited here meanwhile | PATCH, GET | put queued, server's version | Calendar: mine+later, server's version | calendar.changed | here Calendar: mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PATCH, GET | – | Calendar: as before, server's version | calendar.changed; kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 503, edited here meanwhile | PATCH ×4 | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Calendar: mine+later, server's version | calendar.changed; log: pim change not written | here Calendar: mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Calendar: mine+later, old version | calendar.changed; log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, deleted here meanwhile | PATCH, GET | delete queued, old version | Calendar: mine, server's version | calendar.changed | here Calendar: mine, server's version; server mine |
| lost, deleted here meanwhile | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF); delete queued, old version | gone | calendar.changed; log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 401 | PATCH, GET | put queued, old version | Calendar: mine, old version | replay ended | here Calendar: mine, server's version; server mine |
| taken, then the read: 403 | PATCH, GET | put failed after 1, old version (graph: STATUS  :) | Calendar: mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here Calendar: mine, server's version; server mine; queue put failed after 1, old version (graph: STATUS  :) |
| taken, then the read: 500 | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreachable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: Get "URL": no route to host) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreadable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: jsontext: invalid character '<' at start of value) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 404 | PATCH, GET | – | gone | kept.changed; calendar.changed | here Calendar: mine, server's version; server mine |
| nothing to send: no such object here | – | – | gone | – | here gone; server as before |
| service off | – | put queued, server's version | Calendar: mine, server's version | – | here Calendar: mine, server's version; server as before; queue put queued, server's version |
| a kind no replay knows | – | tasks.patch queued after 1, again in 1m0s (pimsync: no replay for "tasks.patch") | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server as before; queue tasks.patch queued after 2, again in 5m0s (pimsync: no replay for "tasks.patch") |

## Outlook event: edit a series and an occurrence

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PATCH ×2, GET instances, PATCH, GET | – | Calendar: mine+occurrence, server's version | – | here Calendar: mine+occurrence, server's version; server mine+occurrence |
| series written, then the occurrence: 401 | PATCH ×2 | put queued, old version | Calendar: mine+occurrence, old version | replay ended | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: 403 | PATCH ×2, GET | – | Calendar: mine, server's version | kept.changed; calendar.refused refused “Mine”; activity: refused ×1; log: event change refused | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: 404 | PATCH ×2 | put queued after 1, again in 1m0s, old version (davx: not found: graph: not found:) | Calendar: mine+occurrence, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: 412 | PATCH ×2, GET | – | Calendar: mine, server's version | kept.changed; calendar.refused changed “Mine”; activity: refused ×1 | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: 503 | PATCH ×5 | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Calendar: mine+occurrence, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: unreachable | PATCH ×2 | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": no route to host) | Calendar: mine+occurrence, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| series written, then the occurrence: lost | PATCH ×2 | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Calendar: mine+occurrence, old version | log: pim change not written | here Calendar: mine, server's version; server mine |

## Outlook event: answer to an invitation

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | GET, POST accept, GET | – | Calendar: mine, server's version | – | here Calendar: mine, server's version; server mine |
| 400; 403; 409; 413 | GET, POST accept, GET | – | Calendar: as before, server's version | kept.changed; calendar.refused refused “FM planning”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | GET, POST accept | put queued, server's version | Calendar: mine, server's version | replay ended | here Calendar: mine, server's version; server mine |
| 404 | GET, POST accept | put queued after 1, again in 1m0s, server's version (davx: not found: graph: not found:) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 410 | GET, POST accept | put queued after 1, again in 1m0s, server's version (graph: the delta link expired:) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| 412 | GET, POST accept, GET | – | Calendar: as before, server's version | kept.changed; calendar.refused changed “FM planning”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 429 | GET, POST accept ×4, GET | – | Calendar: as before, server's version | kept.changed; calendar.refused refused “FM planning”; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 500; 503; 507 | GET, POST accept | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| a Google Tasks 403 from the transport | GET, POST accept | put failed after 1, server's version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | Calendar: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here Calendar: mine, server's version; server as before; queue put failed after 1, server's version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | GET, POST accept, GET, POST accept, GET, POST accept, GET, POST accept, GET, POST accept | put failed after 5, server's version (graph: STATUS  :) | Calendar: mine, server's version | kept.changed; log: pim change not written ×5 | here Calendar: mine, server's version; server as before; queue put failed after 5, server's version (graph: STATUS  :) |
| unreachable | GET, POST accept | put queued after 1, again in 1m0s, server's version (graph: POST URL: Post "URL": no route to host) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| timeout | GET, POST accept | put queued after 1, again in 1m0s, server's version (graph: POST URL: Post "URL": context deadline exceeded) | Calendar: mine, server's version | log: pim change not written | here Calendar: mine, server's version; server mine |
| lost | GET, POST accept | put queued after 1, again in 1m0s, old version (graph: POST URL: Post "URL": unexpected EOF) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| cut | GET, POST accept | put queued after 1, again in 1m0s, old version (graph: POST URL: unexpected EOF) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 401 | GET, POST accept, GET | put queued, old version | Calendar: mine, old version | replay ended | here Calendar: mine, server's version; server mine |
| taken, then the read: 403 | GET, POST accept, GET | put failed after 1, old version (graph: STATUS  :) | Calendar: mine, old version | kept.changed; activity: refused ×1; log: pim change not written | here Calendar: mine, server's version; server mine; queue put failed after 1, old version (graph: STATUS  :) |
| taken, then the read: 500 | GET, POST accept, GET | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreachable | GET, POST accept, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: Get "URL": no route to host) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: unreadable | GET, POST accept, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: jsontext: invalid character '<' at start of value) | Calendar: mine, old version | log: pim change not written | here Calendar: mine, server's version; server mine |
| taken, then the read: 404 | GET, POST accept, GET | – | gone | kept.changed; calendar.changed | here Calendar: mine, server's version; server mine |

## Outlook event: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; deleted elsewhere | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 413 | DELETE | – | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1 | here Calendar: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | delete queued, server's version | gone | replay ended | here gone; server gone |
| 404 | DELETE | – | gone | – | here gone; server as before |
| 410 | DELETE | delete queued after 1, again in 1m0s, server's version (graph: the delta link expired:) | gone | log: pim change not written | here gone; server gone |
| 412 | DELETE | – | gone; will list again | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1 | here Calendar: as before, server's version; server as before |
| 429 | DELETE ×4 | – | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1 | here Calendar: as before, server's version; server as before |
| 500; 507 | DELETE | delete queued after 1, again in 1m0s, server's version (graph: STATUS  :) | gone | log: pim change not written | here gone; server gone |
| 503 | DELETE ×4 | delete queued after 1, again in 1m0s, server's version (graph: STATUS  :) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | delete failed after 1, server's version (graph: DELETE URL: Delete "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (graph: DELETE URL: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×20 | delete failed after 5, server's version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5 | here gone; server as before; queue delete failed after 5, server's version (graph: STATUS  :) |
| unreachable | DELETE | delete queued after 1, again in 1m0s, server's version (graph: DELETE URL: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | delete queued after 1, again in 1m0s, server's version (graph: DELETE URL: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (graph: DELETE URL: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| cut | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (graph: DELETE URL: unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| another field changed elsewhere | DELETE | – | gone; will list again | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1 | here Calendar: theirs, server's version; server theirs |

## Outlook event: undo of a delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST, GET | – | Calendar: as before, server's version | – | here Calendar: as before, server's version; server as before |
| 400; 403; 409; 413 | POST | – | gone | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | put queued, no version | Calendar: as before, no version | replay ended | here Calendar: as before, server's version; server as before |
| 404 | POST | put queued after 1, again in 1m0s, no version (davx: not found: graph: not found:) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| 410 | POST | put queued after 1, again in 1m0s, no version (graph: the delta link expired:) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| 412 | POST | – | gone | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 429 | POST ×4 | – | gone | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1; log: event change refused | here gone; server gone |
| 500; 503; 507 | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| a Google Tasks 403 from the transport | POST | put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | put failed after 5, no version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (graph: STATUS  :) |
| unreachable | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": no route to host) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| timeout | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": context deadline exceeded) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| lost | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| unreadable | POST | put queued after 1, again in 1m0s, no version (graph: created event: jsontext: invalid character '<' at start of value) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |
| cut | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: unexpected EOF) | Calendar: as before, no version | log: pim change not written | here Calendar: as before, server's version; server as before |

## Outlook event: move to another calendar

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; deleted elsewhere | POST, GET, DELETE | – | Second: as before, server's version | – | here Second: as before, server's version; server as before |
| 400; 403; 409; 413 | POST | – | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | put queued, no version; delete queued, server's version | Second: as before, no version | replay ended | here Second: as before, server's version; server as before |
| 404 | POST | put queued after 1, again in 1m0s, no version (davx: not found: graph: not found:); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| 410 | POST | put queued after 1, again in 1m0s, no version (graph: the delta link expired:); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| 412 | POST | – | gone; will list again | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 429 | POST ×4 | – | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1; log: event change refused | here Calendar: as before, server's version; server as before |
| 500; 503; 507 | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| a Google Tasks 403 from the transport | POST | put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1; log: pim change not written; people linked | here Calendar: as before, server's version; server as before; queue put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | put failed after 5, no version (graph: STATUS  :) | gone; will list again | kept.changed; calendar.refused refused “Review” without an ID; log: pim change not written ×5; people linked | here Calendar: as before, server's version; server as before; queue put failed after 5, no version (graph: STATUS  :) |
| unreachable | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": no route to host); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| timeout | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": context deadline exceeded); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| lost | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| unreadable | POST | put queued after 1, again in 1m0s, no version (graph: created event: jsontext: invalid character '<' at start of value); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| cut | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: unexpected EOF); delete queued, server's version | Second: as before, no version | log: pim change not written | here Second: as before, server's version; server as before |
| another field changed elsewhere | POST, GET, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1 | here Calendar: theirs, server's version & Second: as before, server's version; server as before & theirs |
| moved, then the delete: 401 | POST, GET, DELETE | delete queued, server's version | Second: as before, server's version | replay ended | here Second: as before, server's version; server as before |
| moved, then the delete: 403 | POST, GET, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused refused “Review” without an ID; activity: refused ×1 | here Calendar: as before, server's version & Second: as before, server's version; server as before & as before |
| moved, then the delete: 404 | POST, GET, DELETE | – | Second: as before, server's version | – | here Second: as before, server's version; server as before & as before |
| moved, then the delete: 412 | POST, GET, DELETE | – | Second: as before, server's version; will list again | kept.changed; calendar.refused changed “Review” without an ID; activity: refused ×1 | here Calendar: as before, server's version & Second: as before, server's version; server as before & as before |
| moved, then the delete: 503 | POST, GET, DELETE ×4 | delete queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |
| moved, then the delete: unreachable | POST, GET, DELETE | delete queued after 1, again in 1m0s, server's version (graph: DELETE URL: Delete "URL": no route to host) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |
| moved, then the delete: lost | POST, GET, DELETE | delete queued after 1, again in 1m0s, a version the server lacks (graph: DELETE URL: Delete "URL": unexpected EOF) | Second: as before, server's version | log: pim change not written | here Second: as before, server's version; server as before |

## Outlook contact: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST, GET, GET photo | – | Contacts: mine, server's version | people linked | here Contacts: mine, server's version; server mine |
| 400; 403; 409; 413 | POST | put failed after 1, no version (graph: STATUS  :) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: STATUS  :) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | put queued, no version | Contacts: mine, no version | replay ended | here Contacts: mine, server's version; server mine |
| 404 | POST | put queued after 1, again in 1m0s, no version (davx: not found: graph: not found:) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version; server mine |
| 410 | POST | put queued after 1, again in 1m0s, no version (graph: the delta link expired:) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version; server mine |
| 412 | POST | put failed after 1, no version (davx: the object on the server is not the one expected: graph: the item changed on the server:) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (davx: the object on the server is not the one expected: graph: the item changed on the server:) |
| 429 | POST ×4 | put failed after 1, no version (graph: STATUS  :) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: STATUS  :) |
| 500; 503; 507 | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version; server mine |
| a Google Tasks 403 from the transport | POST | put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | put failed after 5, no version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (graph: STATUS  :) |
| unreachable | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": no route to host) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version; server mine |
| timeout | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": context deadline exceeded) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version; server mine |
| lost | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF) | Contacts: mine, no version | log: pim change not written | here Contacts: mine, server's version & Contacts: mine, server's version; server mine & mine |
| unreadable; cut | POST | put accepted, not linked | Contacts: mine, no version | log: created graph contact not linked | here Contacts: mine, no version & Contacts: mine, server's version; server mine; queue put accepted, not linked |
| taken, then the read: 401 | POST, GET | put accepted, awaiting read | Contacts: mine, no version | replay ended | here Contacts: mine, server's version; server mine |
| taken, then the read: 403; taken, then the read: 500; taken, then the read: unreachable; taken, then the read: unreadable | POST, GET | put accepted, awaiting read | Contacts: mine, no version | log: created graph contact not read | here Contacts: mine, server's version; server mine |
| taken, then the read: 404 | POST, GET | – | gone | kept.changed; people linked | here Contacts: mine, server's version; server mine |
| lost, listed here, sent again | POST, GET, GET photo | – | Contacts: mine, server's version & Contacts: mine, server's version | people linked | here Contacts: mine, server's version & Contacts: mine, server's version; server mine & mine |

## Outlook contact: create with a photo

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST, PUT photo, GET, GET photo | – | Contacts: mine, server's version | people linked | here Contacts: mine, server's version; server mine+photo |
| created, then the photo: 401; created, then the photo: 403; created, then the photo: 404; created, then the photo: 412; created, then the photo: unreachable | POST, PUT photo, GET, GET photo | – | Contacts: mine, server's version | log: graph contact photo not written; people linked | here Contacts: mine, server's version; server mine |
| created, then the photo: 503 | POST, PUT photo ×4, GET, GET photo | – | Contacts: mine, server's version | log: graph contact photo not written; people linked | here Contacts: mine, server's version; server mine |
| created, then the photo: lost | POST, PUT photo, GET, GET photo | – | Contacts: mine, server's version | log: graph contact photo not written; people linked | here Contacts: mine, server's version; server mine+photo |

## Outlook contact: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | PATCH, GET photo, GET, GET photo | – | Contacts: mine, server's version | people linked | here Contacts: mine, server's version; server mine |
| 400; 403; 409; 413 | PATCH, GET, GET photo | – | Contacts: as before, server's version | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PATCH | put queued, server's version | Contacts: mine, server's version | replay ended | here Contacts: mine, server's version; server mine |
| 404 | PATCH | put queued after 1, again in 1m0s, server's version (davx: not found: graph: not found:) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| 410 | PATCH | put queued after 1, again in 1m0s, server's version (graph: the delta link expired:) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| 412 | PATCH, GET, GET photo, PATCH, GET, GET photo, PATCH, GET, GET photo, PATCH | – | Contacts: mine, server's version; will list again | kept.changed; people.refused changed “Dee Example”; activity: refused ×1; people linked | here Contacts: mine, server's version; server as before |
| 429 | PATCH ×4, GET, GET photo | – | Contacts: as before, server's version | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: as before, server's version; server as before |
| 500; 507 | PATCH | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| 503 | PATCH ×4 | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| a Google Tasks 403 from the transport | PATCH | put failed after 1, server's version (graph: PATCH URL: Patch "URL": transport: gtasks: STATUS) | Contacts: mine, server's version | kept.changed; activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server as before; queue put failed after 1, server's version (graph: PATCH URL: Patch "URL": transport: gtasks: STATUS) |
| 503 five times | PATCH ×20 | put failed after 5, server's version (graph: STATUS  :) | Contacts: mine, server's version | kept.changed; log: pim change not written ×5 | here Contacts: mine, server's version; server as before; queue put failed after 5, server's version (graph: STATUS  :) |
| unreachable | PATCH | put queued after 1, again in 1m0s, server's version (graph: PATCH URL: Patch "URL": no route to host) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| timeout | PATCH | put queued after 1, again in 1m0s, server's version (graph: PATCH URL: Patch "URL": context deadline exceeded) | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server mine |
| lost | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| cut | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: unexpected EOF) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| another field changed elsewhere; 412, then the second write: unreadable | PATCH, GET, GET photo, PATCH, GET photo, GET, GET photo | – | Contacts: mine, server's version | activity: refused ×1; people linked | here Contacts: mine, server's version; server mine+theirs |
| the same field changed elsewhere | PATCH, GET, GET photo | – | Contacts: theirs, server's version | kept.changed; people.refused changed “Dee Example”; activity: refused ×1; people linked | here Contacts: theirs, server's version; server theirs |
| deleted elsewhere | PATCH | put queued after 1, again in 1m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) | Contacts: mine, a version the server lacks | log: pim change not written | here Contacts: mine, a version the server lacks; server gone; queue put queued after 2, again in 5m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) |
| 412, then the read: 401 | PATCH, GET | put queued, old version | Contacts: mine, old version | activity: refused ×1; replay ended | here Contacts: mine, server's version; server mine+theirs |
| 412, then the read: 403 | PATCH, GET | put failed after 1, old version (graph: STATUS  :) | Contacts: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here Contacts: as before, server's version; server theirs; queue put failed after 1, old version (graph: STATUS  :) |
| 412, then the read: 500 | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, then the read: unreachable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: Get "URL": no route to host) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, then the read: unreadable | PATCH, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: jsontext: invalid character '<' at start of value) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, then the second write: 401 | PATCH, GET, GET photo, PATCH | put queued, old version | Contacts: mine, old version | activity: refused ×1; replay ended | here Contacts: mine, server's version; server mine+theirs |
| 412, then the second write: 403 | PATCH, GET, GET photo, PATCH | put failed after 1, old version (graph: STATUS  :) | Contacts: mine, old version | kept.changed; activity: refused ×2; log: pim change not written | here Contacts: as before, server's version; server theirs; queue put failed after 1, old version (graph: STATUS  :) |
| 412, then the second write: 500 | PATCH, GET, GET photo, PATCH | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, then the second write: unreachable | PATCH, GET, GET photo, PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": no route to host) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, then the second write: 412 | PATCH, GET, GET photo, PATCH, GET, GET photo, PATCH, GET, GET photo, PATCH | – | Contacts: mine, old version; will list again | kept.changed; people.refused changed “Dee Example”; activity: refused ×1; people linked | here Contacts: as before, server's version; server theirs |
| 412, then the second write: lost | PATCH, GET, GET photo, PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Contacts: mine, old version | activity: refused ×1; log: pim change not written | here Contacts: mine, server's version; server mine+theirs |
| 412, edited here meanwhile | PATCH, GET, GET photo, PATCH, GET photo, GET, GET photo | – | Contacts: mine, server's version | people.changed; activity: refused ×1; people linked | here Contacts: mine, server's version; server mine+theirs |
| taken, edited here meanwhile | PATCH, GET photo, GET, GET photo | put queued, server's version | Contacts: mine+later, server's version | people.changed; people linked | here Contacts: mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PATCH, GET, GET photo | – | Contacts: as before, server's version | people.changed; kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: as before, server's version; server as before |
| 503, edited here meanwhile | PATCH ×4 | put queued after 1, again in 1m0s, server's version (graph: STATUS  :) | Contacts: mine+later, server's version | people.changed; log: pim change not written; people linked | here Contacts: mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF) | Contacts: mine+later, old version | people.changed; log: pim change not written; people linked | here Contacts: mine, server's version; server mine |
| taken, deleted here meanwhile | PATCH, GET photo, GET, GET photo | delete queued, old version | Contacts: mine, server's version | people.changed; people linked | here Contacts: mine, server's version; server mine |
| lost, deleted here meanwhile | PATCH | put queued after 1, again in 1m0s, old version (graph: PATCH URL: Patch "URL": unexpected EOF); delete queued, old version | gone | people.changed; log: pim change not written; people linked | here Contacts: mine, server's version; server mine |
| taken, then the read: 401 | PATCH, GET photo | put queued, old version | Contacts: mine, old version | replay ended | here Contacts: mine, server's version; server mine |
| taken, then the read: 403 | PATCH, GET photo, GET | – | Contacts: mine, old version; will list again | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: mine, server's version; server mine |
| taken, then the read: 500 | PATCH, GET photo | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| taken, then the read: unreachable | PATCH, GET photo | put queued after 1, again in 1m0s, old version (graph: GET URL: Get "URL": no route to host) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| taken, then the read: unreadable | PATCH, GET photo, GET | put queued after 1, again in 1m0s, old version (graph: GET URL: jsontext: invalid character '<' at start of value) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| taken, then the read: 404 | PATCH, GET photo, GET | – | gone | kept.changed; people linked | here Contacts: mine, server's version; server mine |
| nothing to send: no such object here | – | – | gone | – | here gone; server as before |
| service off | – | put queued, server's version | Contacts: mine, server's version | – | here Contacts: mine, server's version; server as before; queue put queued, server's version |
| a kind no replay knows | – | tasks.patch queued after 1, again in 1m0s (pimsync: no replay for "tasks.patch") | Contacts: mine, server's version | log: pim change not written | here Contacts: mine, server's version; server as before; queue tasks.patch queued after 2, again in 5m0s (pimsync: no replay for "tasks.patch") |

## Outlook contact: edit with a photo

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | PATCH, GET photo, PUT photo, GET, GET photo | – | Contacts: mine, server's version | people linked | here Contacts: mine, server's version; server mine+photo |
| fields written, then the photo: 401 | PATCH, GET photo, PUT photo | put queued, old version | Contacts: mine, old version | replay ended | here Contacts: mine, server's version; server mine |
| fields written, then the photo: 403 | PATCH, GET photo, PUT photo, GET, GET photo | – | Contacts: mine, server's version | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: mine, server's version; server mine |
| fields written, then the photo: 404 | PATCH, GET photo, PUT photo | put queued after 1, again in 1m0s, old version (davx: not found: graph: not found:) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| fields written, then the photo: 412 | PATCH, GET photo, PUT photo, GET, GET photo | – | Contacts: mine, server's version | kept.changed; people.refused changed “Dee Example”; activity: refused ×1; people linked | here Contacts: mine, server's version; server mine |
| fields written, then the photo: 503 | PATCH, GET photo, PUT photo ×4 | put queued after 1, again in 1m0s, old version (graph: STATUS  :) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| fields written, then the photo: unreachable | PATCH, GET photo, PUT photo | put queued after 1, again in 1m0s, old version (graph: PUT URL: Put "URL": no route to host) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine |
| fields written, then the photo: lost | PATCH, GET photo, PUT photo | put queued after 1, again in 1m0s, old version (graph: PUT URL: Put "URL": unexpected EOF) | Contacts: mine, old version | log: pim change not written | here Contacts: mine, server's version; server mine+photo |

## Outlook contact: remove the photo, which Outlook cannot

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | GET photo, GET, GET photo | – | Contacts: as before, server's version | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here Contacts: as before, server's version; server photo |

## Outlook contact: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 412; 413 | DELETE | – | gone; will list again | kept.changed; people.refused changed “Dee Example” without an ID; activity: refused ×1 | here Contacts: as before, server's version; server as before |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | delete queued, server's version | gone | replay ended | here gone; server gone |
| 404 | DELETE | delete queued after 1, again in 1m0s, server's version (davx: not found: graph: not found:) | gone | log: pim change not written | here gone; server gone |
| 410 | DELETE | delete queued after 1, again in 1m0s, server's version (graph: the delta link expired:) | gone | log: pim change not written | here gone; server gone |
| 429 | DELETE ×4 | – | gone; will list again | kept.changed; people.refused changed “Dee Example” without an ID; activity: refused ×1 | here Contacts: as before, server's version; server as before |
| 500; 507 | DELETE | delete queued after 1, again in 1m0s, server's version (graph: STATUS  :) | gone | log: pim change not written | here gone; server gone |
| 503 | DELETE ×4 | delete queued after 1, again in 1m0s, server's version (graph: STATUS  :) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | delete failed after 1, server's version (graph: DELETE URL: Delete "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server as before; queue delete failed after 1, server's version (graph: DELETE URL: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×20 | delete failed after 5, server's version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5 | here gone; server as before; queue delete failed after 5, server's version (graph: STATUS  :) |
| unreachable | DELETE | delete queued after 1, again in 1m0s, server's version (graph: DELETE URL: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | delete queued after 1, again in 1m0s, server's version (graph: DELETE URL: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (graph: DELETE URL: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone; queue delete queued after 2, again in 5m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) |
| cut | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (graph: DELETE URL: unexpected EOF) | gone | log: pim change not written | here gone; server gone; queue delete queued after 2, again in 5m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) |
| another field changed elsewhere | DELETE | – | gone; will list again | kept.changed; people.refused changed “Dee Example” without an ID; activity: refused ×1 | here Contacts: as before, server's version; server theirs |
| deleted elsewhere | DELETE | delete queued after 1, again in 1m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) | gone | log: pim change not written | here gone; server gone; queue delete queued after 2, again in 5m0s, a version the server lacks (davx: not found: graph: not found: ErrorItemNotFound) |

## Outlook contact: undo of a delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST, GET, GET photo | – | Contacts: as before, server's version | people linked | here Contacts: as before, server's version; server as before |
| 400; 403; 409; 413 | POST | – | Contacts: as before, no version; will list again | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here gone; server gone |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | put queued, no version | Contacts: as before, no version | replay ended | here Contacts: as before, server's version; server as before |
| 404 | POST | put queued after 1, again in 1m0s, no version (davx: not found: graph: not found:) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version; server as before |
| 410 | POST | put queued after 1, again in 1m0s, no version (graph: the delta link expired:) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version; server as before |
| 412 | POST | – | Contacts: as before, no version; will list again | kept.changed; people.refused changed “Dee Example”; activity: refused ×1; people linked | here gone; server gone |
| 429 | POST ×4 | – | Contacts: as before, no version; will list again | kept.changed; people.refused refused “Dee Example”; activity: refused ×1; people linked | here gone; server gone |
| 500; 503; 507 | POST | put queued after 1, again in 1m0s, no version (graph: STATUS  :) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version; server as before |
| a Google Tasks 403 from the transport | POST | put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written; people linked | here gone; server gone; queue put failed after 1, no version (graph: POST URL: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | put failed after 5, no version (graph: STATUS  :) | gone | kept.changed; log: pim change not written ×5; people linked | here gone; server gone; queue put failed after 5, no version (graph: STATUS  :) |
| unreachable | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": no route to host) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version; server as before |
| timeout | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": context deadline exceeded) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version; server as before |
| lost | POST | put queued after 1, again in 1m0s, no version (graph: POST URL: Post "URL": unexpected EOF) | Contacts: as before, no version | log: pim change not written | here Contacts: as before, server's version & Contacts: as before, server's version; server as before & as before |
| unreadable; cut | POST | put accepted, not linked | Contacts: as before, no version | log: created graph contact not linked | here Contacts: as before, no version & Contacts: as before, server's version; server as before; queue put accepted, not linked |

## Google task: create

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken | POST | – | mine, server's version | tasks.changed | here mine, server's version; server mine |
| 400; 403; 409; 410; 412; 413; 429 | POST | tasks.insert failed after 1 (write task: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server gone; queue tasks.insert failed after 1 (write task: gtasks: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | POST | tasks.insert queued | mine, no version | replay ended | here mine, server's version; server mine |
| 404 | POST | tasks.insert queued after 1, again in 1m0s (write task: gtasks: not found) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| 500; 503; 507 | POST | tasks.insert queued after 1, again in 1m0s (write task: gtasks: STATUS) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | POST | tasks.insert failed after 1 (write task: send tasks request: Post "URL": transport: gtasks: STATUS) | gone | kept.changed; activity: refused ×1; log: pim change not written | here gone; server gone; queue tasks.insert failed after 1 (write task: send tasks request: Post "URL": transport: gtasks: STATUS) |
| 503 five times | POST ×5 | tasks.insert failed after 5 (write task: gtasks: STATUS) | gone | kept.changed; log: pim change not written ×5 | here gone; server gone; queue tasks.insert failed after 5 (write task: gtasks: STATUS) |
| unreachable | POST | tasks.insert queued after 1, again in 1m0s (write task: send tasks request: Post "URL": no route to host) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| timeout | POST | tasks.insert queued after 1, again in 1m0s (write task: send tasks request: Post "URL": context deadline exceeded) | mine, no version | log: pim change not written | here mine, server's version; server mine |
| lost | POST | tasks.insert queued after 1, again in 1m0s (write task: send tasks request: Post "URL": unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version & mine, server's version; server mine & mine |
| unreadable | POST | tasks.insert queued after 1, again in 1m0s (decode task: jsontext: invalid character '<' at start of value) | mine, no version | log: pim change not written | here mine, server's version & mine, server's version; server mine & mine |
| cut | POST | tasks.insert queued after 1, again in 1m0s (write task: read tasks response: unexpected EOF) | mine, no version | log: pim change not written | here mine, server's version & mine, server's version; server mine & mine |
| taken, edited here meanwhile | POST | tasks.patch queued | mine, server's version | tasks.changed; tasks.changed | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | POST | tasks.insert failed after 1 (write task: gtasks: STATUS); tasks.patch queued | gone | tasks.changed; kept.changed; activity: refused ×1; log: pim change not written | here gone; server gone; queue tasks.insert failed after 1 (write task: gtasks: STATUS) |
| 503, edited here meanwhile | POST | tasks.insert queued after 1, again in 1m0s (write task: gtasks: STATUS); tasks.patch queued | mine+later, no version | tasks.changed; log: pim change not written | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | POST | tasks.insert queued after 1, again in 1m0s (write task: send tasks request: Post "URL": unexpected EOF); tasks.patch queued | mine+later, no version | tasks.changed; log: pim change not written | here mine+later, server's version & mine, server's version; server mine & mine+later |
| taken, deleted here meanwhile | POST | – | gone | tasks.changed; replay ended | here mine, server's version; server mine |
| lost, deleted here meanwhile | POST | – | gone | tasks.changed; log: pim change not written | here mine, server's version; server mine |

## Google task: edit

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; the same field changed elsewhere | PATCH | – | mine, server's version | tasks.changed | here mine, server's version; server mine |
| 400; 403; 409; 410; 412; 413; 429 | PATCH | tasks.patch failed after 1 (write task: gtasks: STATUS) | mine, server's version; will list again | kept.changed; activity: refused ×1; log: pim change not written | here as before, server's version; server as before; queue tasks.patch failed after 1 (write task: gtasks: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | PATCH | tasks.patch queued | mine, server's version | replay ended | here mine, server's version; server mine |
| 404 | PATCH | – | gone | kept.changed | here as before, server's version; server as before |
| 500; 503; 507 | PATCH | tasks.patch queued after 1, again in 1m0s (write task: gtasks: STATUS) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| a Google Tasks 403 from the transport | PATCH | tasks.patch failed after 1 (write task: send tasks request: Patch "URL": transport: gtasks: STATUS) | mine, server's version; will list again | kept.changed; activity: refused ×1; log: pim change not written | here as before, server's version; server as before; queue tasks.patch failed after 1 (write task: send tasks request: Patch "URL": transport: gtasks: STATUS) |
| 503 five times | PATCH ×5 | tasks.patch failed after 5 (write task: gtasks: STATUS) | mine, server's version; will list again | kept.changed; log: pim change not written ×5 | here as before, server's version; server as before; queue tasks.patch failed after 5 (write task: gtasks: STATUS) |
| unreachable | PATCH | tasks.patch queued after 1, again in 1m0s (write task: send tasks request: Patch "URL": no route to host) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| timeout | PATCH | tasks.patch queued after 1, again in 1m0s (write task: send tasks request: Patch "URL": context deadline exceeded) | mine, server's version | log: pim change not written | here mine, server's version; server mine |
| lost | PATCH | tasks.patch queued after 1, again in 1m0s (write task: send tasks request: Patch "URL": unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| unreadable | PATCH | tasks.patch queued after 1, again in 1m0s (decode task: jsontext: invalid character '<' at start of value) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| cut | PATCH | tasks.patch queued after 1, again in 1m0s (write task: read tasks response: unexpected EOF) | mine, old version | log: pim change not written | here mine, server's version; server mine |
| another field changed elsewhere | PATCH | – | mine+theirs, server's version | tasks.changed | here mine+theirs, server's version; server mine+theirs |
| deleted elsewhere | PATCH | – | gone | kept.changed | here gone; server gone |
| taken, edited here meanwhile | PATCH | tasks.patch queued | mine, server's version | tasks.changed; tasks.changed | here mine+later, server's version; server mine+later |
| 403, edited here meanwhile | PATCH | tasks.patch failed after 1 (write task: gtasks: STATUS); tasks.patch queued | mine+later, server's version; will list again | tasks.changed; kept.changed; activity: refused ×1; log: pim change not written | here later, server's version; server later; queue tasks.patch failed after 1 (write task: gtasks: STATUS) |
| 503, edited here meanwhile | PATCH | tasks.patch queued after 1, again in 1m0s (write task: gtasks: STATUS); tasks.patch queued | mine+later, server's version | tasks.changed; log: pim change not written | here mine+later, server's version; server mine+later |
| lost, edited here meanwhile | PATCH | tasks.patch queued after 1, again in 1m0s (write task: send tasks request: Patch "URL": unexpected EOF); tasks.patch queued | mine+later, old version | tasks.changed; log: pim change not written | here mine+later, server's version; server mine+later |
| taken, deleted here meanwhile | PATCH | – | mine, server's version | tasks.changed; tasks.changed | here mine, server's version; server mine |
| lost, deleted here meanwhile | PATCH | tasks.delete queued after 1, again in 1m0s (write task: send tasks request: Patch "URL": unexpected EOF) | gone | tasks.changed; log: pim change not written | here gone; server gone |
| nothing to send: no such object here | – | – | gone | – | here as before, server's version; server as before |
| service off | – | tasks.patch queued | mine, server's version | – | here mine, server's version; server as before; queue tasks.patch queued |
| a kind no replay knows | PROPFIND | put queued after 1, again in 1m0s, no version (discover the caldav home: davx: not found: URL) | mine, server's version | log: pim change not written | here mine, server's version; server as before; queue put queued after 2, again in 5m0s, no version (discover the caldav home: davx: not found: URL) |
| a payload nobody can read | – | tasks.patch queued after 1, again in 1m0s (pimsync: task change: json: cannot unmarshal JSON array into Go store.TaskChange) | mine, server's version | log: pim change not written | here mine, server's version; server as before; queue tasks.patch queued after 2, again in 5m0s (pimsync: task change: json: cannot unmarshal JSON array into Go store.TaskChange) |

## Google task: delete

| Answer | Sent | Queue | Copy here | Told | In the end |
|---|---|---|---|---|---|
| taken; unreadable; another field changed elsewhere; deleted elsewhere | DELETE | – | gone | – | here gone; server gone |
| 400; 403; 409; 410; 412; 413; 429 | DELETE | tasks.delete failed after 1 (delete task: gtasks: STATUS) | gone; will list again | kept.changed; activity: refused ×1; log: pim change not written | here as before, server's version; server as before; queue tasks.delete failed after 1 (delete task: gtasks: STATUS) |
| 401; the sign-in is to be done again; a Google Tasks 403 and a sign-in to do again from the transport | DELETE | tasks.delete queued | gone | replay ended | here gone; server gone |
| 404 | DELETE | – | gone | – | here as before, server's version; server as before |
| 500; 503; 507 | DELETE | tasks.delete queued after 1, again in 1m0s (delete task: gtasks: STATUS) | gone | log: pim change not written | here gone; server gone |
| a Google Tasks 403 from the transport | DELETE | tasks.delete failed after 1 (delete task: send tasks request: Delete "URL": transport: gtasks: STATUS) | gone; will list again | kept.changed; activity: refused ×1; log: pim change not written | here as before, server's version; server as before; queue tasks.delete failed after 1 (delete task: send tasks request: Delete "URL": transport: gtasks: STATUS) |
| 503 five times | DELETE ×5 | tasks.delete failed after 5 (delete task: gtasks: STATUS) | gone; will list again | kept.changed; log: pim change not written ×5 | here as before, server's version; server as before; queue tasks.delete failed after 5 (delete task: gtasks: STATUS) |
| unreachable | DELETE | tasks.delete queued after 1, again in 1m0s (delete task: send tasks request: Delete "URL": no route to host) | gone | log: pim change not written | here gone; server gone |
| timeout | DELETE | tasks.delete queued after 1, again in 1m0s (delete task: send tasks request: Delete "URL": context deadline exceeded) | gone | log: pim change not written | here gone; server gone |
| lost | DELETE | tasks.delete queued after 1, again in 1m0s (delete task: send tasks request: Delete "URL": unexpected EOF) | gone | log: pim change not written | here gone; server gone |
| cut | DELETE | tasks.delete queued after 1, again in 1m0s (delete task: read tasks response: unexpected EOF) | gone | log: pim change not written | here gone; server gone |
