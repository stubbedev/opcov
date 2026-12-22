<?php

namespace App\Overlaid;

abstract class Overridden
{
    protected const int SIZE = 1;

    protected function sized(): int
    {
        if (static::SIZE > 1) {
            return 1;
        }
        if ($this::SIZE > 1) {
            return 2;
        }
        return 0;
    }

    protected function defaulted(): array
    {
        return ['a'];
    }

    abstract protected function abstracted(): array;

    public function render(): void
    {
        foreach ($this->defaulted() as $defaultedRow) {
        }
        foreach ($this->abstracted() as $abstractedRow) {
        }
    }

    public static function anonymous(): self
    {
        return new class extends Overridden {
            protected const int SIZE = 2;

            protected function defaulted(): array
            {
                return [];
            }

            protected function abstracted(): array
            {
                return ['a'];
            }
        };
    }
}
