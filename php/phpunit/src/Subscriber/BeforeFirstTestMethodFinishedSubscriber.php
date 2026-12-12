<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Subscriber;

use OpCov\PHPUnit\Bucket;
use PHPUnit\Event\Test\BeforeFirstTestMethodFinished;
use PHPUnit\Event\Test\BeforeFirstTestMethodFinishedSubscriber as BeforeFirstTestMethodFinishedEventSubscriber;

final readonly class BeforeFirstTestMethodFinishedSubscriber implements BeforeFirstTestMethodFinishedEventSubscriber
{
    #[\Override]
    public function notify(BeforeFirstTestMethodFinished $event): void
    {
        Bucket::classSetup($event->testClassName())->attributeWhatRan();
    }
}
