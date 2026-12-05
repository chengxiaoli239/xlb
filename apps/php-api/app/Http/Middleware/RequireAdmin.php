<?php

namespace App\Http\Middleware;

use App\Http\Middleware\Concerns\TerminatesInactiveSession;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

class RequireAdmin
{
    use TerminatesInactiveSession;

    /**
     * Handle an incoming request.
     *
     * @param  Closure(Request): (Response)  $next
     */
    public function handle(Request $request, Closure $next): Response
    {
        $user = $request->user();

        // Defense in depth: even if the global EnsureActiveAccount guard is absent,
        // an inactive account must never reach a high-sensitivity admin endpoint.
        if ($user !== null && $user->status !== 'active') {
            return $this->terminateInactiveSession($request);
        }

        if ($user?->role !== 'admin') {
            return response()->json(['error' => ['code' => 'forbidden', 'message' => '需要管理员权限']], 403);
        }

        return $next($request);
    }
}
