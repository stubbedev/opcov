<?php

namespace Tests\Feature;

use App\Facades\Ledger;
use App\Services\Gateway;
use App\Services\Mailer;
use Mockery;
use Mockery\MockInterface;
use Tests\TestCase;

class MockTest extends TestCase
{
    public function test_facade_expectations(): void
    {
        Ledger::shouldReceive('record')->once();
        Ledger::expects('total');
        Ledger::partialMock()->shouldReceive('close');
    }

    public function test_mockery_mocks(): void
    {
        $mailer = Mockery::mock(Mailer::class);
        $mailer->shouldReceive('send->wasSent');
        Mockery::spy(Mailer::class)->shouldHaveReceived('queue');
        Mockery::mock(Gateway::class, ['settle' => null]);
    }

    public function test_container_mocks(): void
    {
        $this->mock(Gateway::class, function (MockInterface $mock) {
            $mock->shouldReceive('charge');
        });
        $this->partialMock(Gateway::class)->allows(['refund' => true]);
        $this->spy(Mailer::class)->shouldReceive()->forget();
        $this->mock(Gateway::class)->expects()->void();
    }
}
