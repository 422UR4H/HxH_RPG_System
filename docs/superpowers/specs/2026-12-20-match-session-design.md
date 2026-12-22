# Authentication continuity on game table entry

## Goal

Masters and players should be able to play for up to 48 hours after entering the table without losing access to normal login expiry. A match can span any number of play sessions. Authentication expiry never ends a match.

## Entry and resumption

Lobby start and direct entry into an ongoing match share the game route. Check the session there before connecting the table WebSocket. Opening a lobby grants no extension. If the login expires while waiting, request login on entry and return the user to the table after authentication and access checks.

Password login lasts seven days with an absolute cap of nine days from that login. On entry the server checks that the match has started, remains open and the authenticated user is its master or an authorized player. For a fresh entry apply these rules in order using server time.

1. Invalid or expired credentials require login. Unauthorized entry never grants an extension.
2. With at least 48 hours left, keep the credential.
3. With less than 48 hours left, if a full 48 hours fit before the absolute cap, renew until 48 hours after entry.
4. Otherwise require login before a new play session and preserve the destination.

Network reconnection or reloading the same table in the same tab within the granted window continues with the valid credential. Keep a tab-local entry reference bound to the session, account and match with the window end. Clear it on in-app departure, account switch or logout. This reference only skips repeated entry preparation. It never replaces access checks or extends deadlines. Returning another day in a new tab or after leaving the table counts as fresh entry.

Boundary example. Entry two hours before day seven extends validity to eight days and 22 hours after login. Reloading after 25 hours preserves the remaining 23 hours. Leaving and making a fresh entry then requires a password.

## Technical boundaries

The server preserves identity and original login time through every renewal, including reuse of older credentials. For existing seven-day tokens without an explicit origin, derive it from signed expiration minus seven days. An extension never starts a new nine-day period. Copied credentials remain usable while valid. The cap limits potential extension to two days beyond original validity.

Persist the renewed session before publishing it to cache and browser. Handle concurrent and repeated entries without compounding extensions. Stale responses must never replace the current login. Keep HTTP and table connection authorization consistent. Allow retry after transient failures. General session revocation, changes to the lifetime of already open sockets and a full refresh token system are outside scope.

## Alternatives and verification

Seven fixed days leave weekly groups exposed. Early password prompts avoid extensions but interrupt entry. Bounded renewal was chosen to reduce interruptions. Lobby renewal would also cover people who only opened the room.

Cover both roles and entry paths, lobby without play, exact 48-hour and nine-day boundaries, expired login, denied access, ended match, reload, reconnect, fresh entry, concurrency and server restart. Check renewed credentials on history requests and the WebSocket.
