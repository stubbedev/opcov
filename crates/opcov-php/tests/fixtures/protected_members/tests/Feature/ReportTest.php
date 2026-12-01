<?php

namespace Tests\Feature;

use Illuminate\Foundation\Testing\TestCase;

class ReportTest extends TestCase
{
    public function test_report(): void
    {
        $this->artisan('app:detailed-report');
    }
}
