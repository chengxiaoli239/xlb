<?php

namespace Tests\Feature;

use App\Http\Middleware\EnsureActiveAccount;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Tests\TestCase;

/**
 * Locks the session-layer status guard. Login already rejects non-active accounts,
 * but a session established while the account was active used to keep working after
 * the account was suspended/disabled. These tests prove such stale sessions are now
 * failed closed (401, session destroyed) on both /api/v1/me/* and /api/v1/admin/*,
 * while active sessions and unauthenticated public routes are unaffected.
 */
final class InactiveAccountSessionTest extends TestCase
{
    use RefreshDatabase;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seed();
    }

    private function suspendMember(string $status = 'suspended'): void
    {
        DB::table('users')->where('id', 'user-member')->update(['status' => $status]);
        // Re-attach a fresh model so the guard sees the persisted status, mirroring
        // a real follow-up request where the session is resolved from the database.
        $this->actingAs(User::findOrFail('user-member'));
    }

    public function test_suspended_account_cannot_reuse_session_on_me_endpoints(): void
    {
        $this->suspendMember();

        $response = $this->getJson('/api/v1/me/overview')
            ->assertUnauthorized()
            ->assertJsonPath('error.code', 'account_inactive');

        $this->assertSame(['error' => [
            'code' => 'account_inactive',
            'message' => '账号状态异常，请重新登录',
        ]], $response->json());
        // The session is destroyed, so the very next request is a guest.
        $this->assertGuest();
        $this->getJson('/api/v1/me/overview')->assertUnauthorized();
    }

    public function test_disabled_account_is_blocked_too(): void
    {
        $this->suspendMember('disabled');

        $this->getJson('/api/v1/me/devices')
            ->assertUnauthorized()
            ->assertJsonPath('error.code', 'account_inactive');
        $this->getJson('/api/v1/me/orders')->assertUnauthorized();
    }

    public function test_unknown_status_is_failed_closed(): void
    {
        $this->suspendMember('quarantined');

        $this->getJson('/api/v1/me/overview')
            ->assertUnauthorized()
            ->assertJsonPath('error.code', 'account_inactive');
    }

    public function test_suspended_admin_cannot_reach_admin_endpoints(): void
    {
        DB::table('users')->where('id', 'user-admin')->update(['status' => 'suspended']);

        foreach (['/api/v1/admin/summary', '/api/v1/admin/nodes', '/api/v1/admin/orders'] as $uri) {
            // Re-establish the stale session per endpoint: the guard destroys it on
            // the first hit, so a reused client would otherwise just be a guest.
            $this->actingAs(User::findOrFail('user-admin'));
            $this->getJson($uri)
                ->assertUnauthorized()
                ->assertJsonPath('error.code', 'account_inactive');
        }
        $this->assertGuest();
    }

    public function test_admin_guard_blocks_inactive_account_even_without_global_guard(): void
    {
        // Bypass the global EnsureActiveAccount guard to prove the admin middleware
        // has its own independent status check (defense in depth).
        $this->withoutMiddleware(EnsureActiveAccount::class);

        DB::table('users')->where('id', 'user-admin')->update(['status' => 'suspended']);
        $this->actingAs(User::findOrFail('user-admin'));

        $this->getJson('/api/v1/admin/summary')
            ->assertUnauthorized()
            ->assertJsonPath('error.code', 'account_inactive');
    }

    public function test_active_account_keeps_working(): void
    {
        $this->actingAs(User::findOrFail('user-member'));

        $this->getJson('/api/v1/me/overview')->assertOk();
        $this->getJson('/api/v1/me/devices')->assertOk();
        $this->actingAs(User::findOrFail('user-admin'));
        $this->getJson('/api/v1/admin/summary')->assertOk();
    }

    public function test_public_routes_are_not_affected_by_the_session_guard(): void
    {
        $this->getJson('/api/health')->assertOk();
        $this->getJson('/api/v1/auth/csrf')->assertOk();
        $this->getJson('/api/v1/auth/session')->assertOk()->assertJsonPath('data', null);
        $this->postJson('/api/v1/auth/login', [
            'email' => 'member@xlb.local',
            'password' => 'member-local-2026',
        ])->assertOk();
        $this->getJson('/api/v1/me/overview')->assertOk();
    }

    public function test_node_agent_certificate_route_is_not_hijacked_by_session_guard(): void
    {
        // No user session here: the request must reach the certificate middleware and
        // fail with its own code, not 'account_inactive'.
        $this->postJson('/v1/node-quota/reservations', [])
            ->assertUnauthorized()
            ->assertJsonPath('error.code', 'node_certificate_invalid');
    }
}
