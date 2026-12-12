<?php

namespace App;

final class Tokens
{
    public function ensureTokensLeft(bool $left): void
    {
        if ($left) {
            return;
        }

        $this->throwUsedUp();
    }

    public function staticEnding(): void
    {
        self::fail();
    }

    public function returning(): void
    {
        $this->log();
    }

    private function throwUsedUp(): never
    {
        throw new \RuntimeException('used up');
    }

    private static function fail(): never
    {
        throw new \RuntimeException('failed');
    }

    private function log(): void
    {
    }
}
