<?php

declare(strict_types=1);

namespace Opcov\Measure\Session;

trait DiscardsWhatItStopped
{
    abstract public function stop(string $test): mixed;

    public function discard(string $test): void
    {
        $this->stop($test);
    }
}
