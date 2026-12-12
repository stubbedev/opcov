<?php

namespace App;

use Acme\Kit\Box;

final class Boxed
{
    public function registered(Registry $registry, int $id): void
    {
        echo $registry->find($id)?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function filledByCallee(array $map, string $key): void
    {
        $box = new Box(CleanType::ADMIN);
        $this->fill($box, $map, $key);
        echo $box->get()?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function set(array $map, string $key): void
    {
        $box = new Box(CleanType::ADMIN);
        $box->set($map[$key]);
        echo $box->get()?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function aliased(array $map, string $key): void
    {
        $box = new Box(CleanType::ADMIN);
        $alias = $box;
        $alias->set($map[$key]);
        echo $box->get()?->value;
    }

    public function kept(): void
    {
        $box = new Box(CleanType::ADMIN);
        $box->set(CleanType::SHARED);
        echo $box->get()?->value;
    }

    /**
     * @param Box<CleanType> $box
     * @param array<string, CleanType> $map
     */
    private function fill(Box $box, array $map, string $key): void
    {
        $box->set($map[$key]);
    }
}
