<?php

namespace Tests\Feature;

use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Tests\TestCase;

/**
 * Locks the RequireAdmin permission boundary that guards the 37 /api/v1/admin endpoints
 * (node deployment, subscription route publish/rollback, order refund, plan pricing,
 * client catalog). The middleware must fail closed for guests, members, and any role
 * value that is not the exact string 'admin'.
 */
final class AdminRoleBoundaryTest extends TestCase
{
    use RefreshDatabase;

    protected function setUp(): void
    {
        parent::setUp();
        $this->seed();
    }

    public function test_guest_cannot_reach_admin_endpoints(): void
    {
        $this->getJson('/api/v1/admin/summary')->assertUnauthorized();
        $this->getJson('/api/v1/admin/nodes')->assertUnauthorized();
    }

    public function test_member_role_is_forbidden_on_admin_endpoints(): void
    {
        $this->actingAs(User::findOrFail('user-member'));

        $this->getJson('/api/v1/admin/summary')
            ->assertForbidden()
            ->assertJsonPath('error.code', 'forbidden');
        $this->getJson('/api/v1/admin/nodes')->assertForbidden();
        $this->getJson('/api/v1/admin/orders')->assertForbidden();
        $this->getJson('/api/v1/admin/subscription-routes')->assertForbidden();
        $this->getJson('/api/v1/admin/clients')->assertForbidden();
    }

    public function test_role_must_be_exactly_admin_not_a_case_variant_or_label(): void
    {
        foreach (['Admin', 'ADMIN', 'administrator', 'admin ', ' admin', ''] as $role) {
            DB::table('users')->where('id', 'user-member')->update(['role' => $role]);
            $this->actingAs(User::findOrFail('user-member'));

            $this->getJson('/api/v1/admin/summary')
                ->assertForbidden()
                ->assertJsonPath('error.code', 'forbidden');
        }
    }

    public function test_admin_role_is_not_blocked_by_the_admin_middleware(): void
    {
        $this->actingAs(User::findOrFail('user-admin'));

        // A 200 here means the admin middleware let the request through; the endpoint
        // itself returned successfully. It must not be denied by the role guard.
        $this->getJson('/api/v1/admin/summary')->assertOk();
    }

    public function test_admin_forbidden_response_does_not_leak_endpoint_details(): void
    {
        $this->actingAs(User::findOrFail('user-member'));

        $response = $this->getJson('/api/v1/admin/nodes')->assertForbidden();
        $this->assertSame(['error' => ['code' => 'forbidden', 'message' => '需要管理员权限']], $response->json());
    }
}
