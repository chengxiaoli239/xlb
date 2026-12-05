<?php

namespace App\Http\Middleware;

use App\Http\Middleware\Concerns\TerminatesInactiveSession;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Session-layer status guard. Login already requires status='active', but a session
 * established while the account was active survived later suspension/disablement and
 * kept working on /api/v1/me/* and /api/v1/admin/*. This middleware closes that gap:
 * any authenticated request whose account status is not exactly 'active' is failed
 * closed with 401 and its session is destroyed. Unknown statuses are rejected too.
 */
final class EnsureActiveAccount
{
    use TerminatesInactiveSession;

    /**
     * @param  Closure(Request): (Response)  $next
     */
    public function handle(Request $request, Closure $next): Response
    {
        $user = $request->user();

        if ($user !== null && $user->status !== 'active') {
            return $this->terminateInactiveSession($request);
        }

        return $next($request);
    }
}
