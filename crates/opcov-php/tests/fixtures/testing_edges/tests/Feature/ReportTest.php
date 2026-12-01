<?php

namespace Tests\Feature;

use App\Http\Controllers\AdminController;
use App\Http\Controllers\ReportController;
use Tests\TestCase;

class ReportTest extends TestCase
{
    public function test_an_invokable_action(): void
    {
        $this->get(action(ReportController::class));
    }

    public function test_a_pair_action_and_a_query_string(): void
    {
        $this->get(action([AdminController::class, 'dashboard']) . '?tab=1');
    }

    public function test_a_name_the_routes_do_not_define(): void
    {
        $this->get(route('missing'));
    }
}
