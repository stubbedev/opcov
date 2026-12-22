<?php

namespace App\Overlaid;

trait Traits
{
    public function flagged(): int
    {
        if ($this->flag()) {
            return 1;
        }
        if ($this->agreed()) {
            return 2;
        }
        if (self::LIMIT > 1) {
            return 3;
        }
        $self = $this;
        if ($self->flag()) {
            return 4;
        }
        if ($this->guessed()) {
            return 5;
        }
        return 0;
    }

    private function guessed()
    {
        return false;
    }

    public function looped(): void
    {
        foreach ($this->differing() as $differingRow) {
        }
        foreach ($this->filling() as $fillingRow) {
        }
    }
}

final class Off
{
    use Traits;

    private const int LIMIT = 1;

    private function flag(): false
    {
        return false;
    }

    private function agreed(): true
    {
        return true;
    }

    private function differing(): array
    {
        return [];
    }

    private function filling(): array
    {
        return [1];
    }
}

final class On
{
    use Traits;

    private const int LIMIT = 2;

    private function guessed()
    {
        return true;
    }

    private function flag(): true
    {
        return true;
    }

    private function agreed(): true
    {
        return true;
    }

    private function differing(): array
    {
        return [1];
    }

    private function filling(): array
    {
        return [1, 2];
    }
}
