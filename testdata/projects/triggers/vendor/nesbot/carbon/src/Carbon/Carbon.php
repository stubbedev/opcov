<?php

namespace Carbon;

class Carbon
{
    public function format(string $format): string
    {
        return '';
    }

    /** @return static */
    public function startOfDay()
    {
        return $this;
    }

    public function toImmutable(): CarbonImmutable
    {
        return new CarbonImmutable();
    }
}
