<?php

namespace Tests\Feature;

use App\Http\Controllers\ReportController;
use Tests\TestCase;

class OrderTest extends TestCase
{
    private const SHOW = 'orders.show';

    private string $creating;

    protected function setUp(): void
    {
        $this->creating = url('/orders/create');
    }

    public function test_lists_orders_by_name(): void
    {
        $this->get(route('orders.index'))->assertOk();
    }

    public function test_shows_an_order_by_a_constant_name(): void
    {
        $this->withHeaders([])->getJson(route(self::SHOW, ['order' => 1]));
    }

    public function test_stores_an_order_by_uri(): void
    {
        $this->post('/orders', ['total' => 1]);
    }

    public function test_updates_an_interpolated_uri(): void
    {
        $id = 5;
        $this->putJson("/orders/{$id}");
    }

    public function test_deletes_through_json(): void
    {
        $this->json('DELETE', 'http://localhost/orders/5?force=1');
    }

    public function test_creates_through_a_property(): void
    {
        $this->get($this->creating);
    }

    public function test_reports_through_an_action(): void
    {
        $this->get(action(ReportController::class));
    }

    public function test_profile_through_a_variable(): void
    {
        $url = route('profile.show');
        $this->get($url);
    }

    public function test_admin_by_name_and_uri(): void
    {
        $this->get(route('admin.dashboard'));
        $this->get('/admin/settings');
    }

    public function test_api_uri(): void
    {
        $this->getJson('/api/orders');
    }

    public function test_unknown_uri(): void
    {
        $this->get($this->somewhere());
    }

    private function somewhere(): string
    {
        return 'orders';
    }
}
