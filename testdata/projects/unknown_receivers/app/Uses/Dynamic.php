<?php

namespace App\Uses;

use App\Receipts\Label;
use App\Receipts\PartyAgreement;

final class Dynamic
{
    public function meta(string $meta): object
    {
        $class = 'App\\Meta\\' . $meta;
        return new $class($this);
    }

    public function batch(string $jobClass, array $ids): object
    {
        return new $jobClass(1, $ids, 'a', 'b');
    }

    public function receipt(string $mailClass, PartyAgreement $agreement, string $baseUrl): object
    {
        return new $mailClass($agreement, $baseUrl, []);
    }

    public function labelled(string $class, Label $label): object
    {
        return new $class($label, 'realm', []);
    }

    public function spread(string $class, array $arguments): object
    {
        return new $class(...$arguments);
    }

    public function named(string $meta): object
    {
        $class = self::metaClass($meta);
        return new $class($this);
    }

    public function bare(string $meta): object
    {
        $class = self::metaClass($meta);
        return new $class();
    }

    public function joined(string $meta): object
    {
        $class = __NAMESPACE__ . '\\' . $meta . 'Meta';
        return new $class($this);
    }

    private static function metaClass(string $meta): string
    {
        return sprintf('%s\%s', __NAMESPACE__, ucfirst($meta) . 'Meta');
    }
}
