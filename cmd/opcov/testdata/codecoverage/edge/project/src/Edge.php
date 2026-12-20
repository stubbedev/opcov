<?php

namespace Edge;

interface Shape
{
    public function area(): float;
}

enum Suit: string
{
    case Hearts = 'H';
    case Spades = 'S';

    public function color(): string
    {
        return match ($this) {
            Suit::Hearts => 'Red',
            Suit::Spades => 'Black',
        };
    }
}

final class Circle implements Shape
{
    public function __construct(
        private readonly float $radius,
    ) {
    }

    public function area(): float
    {
        $value = M_PI
            * $this->radius
            * $this->radius;
        return round(
            $value,
            2,
        );
    }

    public function describe(): string
    {
        try {
            return sprintf('circle %F', $this->area());
        } catch (\Throwable $e) {
            return 'broken';
        } finally {
            $this->radius > 0 ?: throw new \LogicException('negative');
        }
    }

    public function unreachable(): int
    {
        return 1;
        echo 'never';
    }

    public function factory(): object
    {
        return new class {
            public function hello(): string
            {
                return 'hi';
            }
        };
    }
}
