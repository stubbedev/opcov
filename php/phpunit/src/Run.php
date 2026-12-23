<?php

declare(strict_types=1);

namespace OpCov\PHPUnit;

use Throwable;

final readonly class Run
{
    public function __construct(
        private Settings $settings,
        private Lifecycle $lifecycle,
    ) {}

    public function testPreparationStarted(string $test): void
    {
        try {
            $this->lifecycle->begin($test);
            \opcov\start();
        } catch (Throwable $cause) {
            Abort::because(sprintf('starting the collection of test %s', $test), $cause);
        }
    }

    public function testPrepared(string $test): void
    {
        try {
            $this->lifecycle->prepared($test);
        } catch (Throwable $cause) {
            Abort::because(sprintf('tracking test %s', $test), $cause);
        }
    }

    public function testConsideredRisky(string $test): void
    {
        try {
            $this->lifecycle->risky($test);
        } catch (Throwable $cause) {
            Abort::because(sprintf('tracking test %s', $test), $cause);
        }
    }

    public function testSkippedOrIncomplete(string $test): void
    {
        try {
            $this->end($this->lifecycle->skippedOrIncomplete($test));
        } catch (Throwable $cause) {
            Abort::because(sprintf('ending the collection of test %s', $test), $cause);
        }
    }

    public function testFailedOrErrored(string $test): void
    {
        try {
            $this->end($this->lifecycle->failedOrErrored($test));
        } catch (Throwable $cause) {
            Abort::because(sprintf('ending the collection of test %s', $test), $cause);
        }
    }

    public function testFinished(string $test): void
    {
        try {
            $this->end($this->lifecycle->finished($test));
        } catch (Throwable $cause) {
            Abort::because(sprintf('ending the collection of test %s', $test), $cause);
        }
    }

    public function applicationFinished(): void
    {
        try {
            $this->lifecycle->assertIdle();
            \opcov\ensure_can_collect();
            $token = getenv('TEST_TOKEN');
            $path = $this->settings->output->resolve($token === false ? null : $token);
            ReportOutput::ensureDirectory($path);
            \opcov\write_report($path, $this->settings->reportOptions());
            ReportOutput::verifySchema($path);
        } catch (Throwable $cause) {
            Abort::because('writing the opcov report', $cause);
        }
    }

    private function end(?Ending $ending): void
    {
        if ($ending === null) {
            return;
        }

        \opcov\finish($ending->attributedTo);
    }
}
