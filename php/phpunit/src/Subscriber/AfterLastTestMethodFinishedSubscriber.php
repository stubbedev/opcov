<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Subscriber;

use OpCov\PHPUnit\Bucket;
use PHPUnit\Event\Test\AfterLastTestMethodFinished;
use PHPUnit\Event\Test\AfterLastTestMethodFinishedSubscriber as AfterLastTestMethodFinishedEventSubscriber;

final readonly class AfterLastTestMethodFinishedSubscriber implements AfterLastTestMethodFinishedEventSubscriber
{
    #[\Override]
    public function notify(AfterLastTestMethodFinished $event): void
    {
        Bucket::classSetup($event->testClassName())->attributeWhatRan();
    }
}
