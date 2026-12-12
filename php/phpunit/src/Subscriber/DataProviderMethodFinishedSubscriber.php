<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Subscriber;

use OpCov\PHPUnit\Bucket;
use PHPUnit\Event\Test\DataProviderMethodFinished;
use PHPUnit\Event\Test\DataProviderMethodFinishedSubscriber as DataProviderMethodFinishedEventSubscriber;

final readonly class DataProviderMethodFinishedSubscriber implements DataProviderMethodFinishedEventSubscriber
{
    #[\Override]
    public function notify(DataProviderMethodFinished $event): void
    {
        Bucket::providers($event->testMethod()->className())->attributeWhatRan();
    }
}
