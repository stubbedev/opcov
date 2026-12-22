<?php

namespace App;

class Child extends Base implements Contract
{
    use Greets;

    public function run(int $times): string
    {
        return $this->base($times > 1)
            . helper($times);
    }

    public function idle(): int
    {
        return 0;
    }
}
