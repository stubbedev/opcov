<?php

namespace App\Uses;

use App\Models\Product;

class Listing
{
    public function untyped($item, string $class): string
    {
        return $item->description . $item->format() . $item->pad() . $class::LIMIT;
    }

    public function typed(Product $product): string
    {
        return $product->description . $product->format() . $product->pad() . Product::LIMIT;
    }

    public function dynamic($item, string $member): mixed
    {
        return $item->$member;
    }
}
