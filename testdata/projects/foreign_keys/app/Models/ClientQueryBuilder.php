<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Builder;

/**
 * @template TModel of \App\Models\Client
 *
 * @extends \Illuminate\Database\Eloquent\Builder<TModel>
 */
final class ClientQueryBuilder extends Builder
{
    /**
     * @param  array<int, int>  $clientIds
     */
    public function forClients(array $clientIds): self
    {
        return $this->whereIn('clients.id', $clientIds);
    }

    public function active(): self
    {
        return $this->where('clients.active', true);
    }
}
