<?php

namespace App;

const VERSION = '1';

function helper(): void
{
}

interface Renders
{
    public function render(): string;
}

trait Logs
{
    private function log(): void
    {
    }

    protected function trace(): void
    {
    }
}

abstract class Base implements Renders
{
    use Logs;

    public const LIMIT = 10;

    protected array $map = [
        'a' => 1,
        0x2 => 2,
    ];

    public function __construct(protected string $title)
    {
    }

    protected function shared(): void
    {
    }

    public function render(): string
    {
        $inner = new class {
            public function inner(): void
            {
            }
        };

        return '';
    }
}

final class Child extends Base
{
    public function render(): string
    {
        return '';
    }
}

final class Stranger
{
}

enum Suit: string
{
    case Hearts = 'h';
}
