<?php

namespace Tests\Feature;

use App\Services\Gateway;
use App\Services\Mailer;
use Tests\TestCase;

class PhpunitMockTest extends TestCase
{
    public function test_phpunit_mocks(): void
    {
        $mailer = $this->createMock(Mailer::class);
        $mailer->expects($this->once())->method('send');
        $this->createStub(Gateway::class)->method('charge');
        $this->createPartialMock(Gateway::class, ['refund']);
        $this->getMockBuilder(Mailer::class)->onlyMethods(['queue'])->getMock();
    }
}
