<?php

namespace App\Http\Middleware\Concerns;

use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;

/**
 * Shared fail-closed session termination for accounts whose status is no longer
 * 'active'. Used by both the global guard and the admin guard so that a suspended
 * or disabled account cannot reuse an already-established session on any endpoint,
 * and so that both layers emit the identical, detail-free response.
 */
trait TerminatesInactiveSession
{
    private function terminateInactiveSession(Request $request): JsonResponse
    {
        Auth::guard('web')->logout();
        $request->session()->invalidate();
        $request->session()->regenerateToken();

        return response()->json([
            'error' => [
                'code' => 'account_inactive',
                'message' => '账号状态异常，请重新登录',
            ],
        ], 401);
    }
}
