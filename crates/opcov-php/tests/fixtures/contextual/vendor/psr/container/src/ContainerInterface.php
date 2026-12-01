<?php

declare(strict_types=1);

namespace Psr\Container;

interface ContainerInterface
{
    /**
     * @param string $id
     *
     * @return mixed
     */
    public function get(string $id);

    public function has(string $id): bool;
}
