<?php

namespace Illuminate\Foundation\Auth\Access;

use Illuminate\Contracts\Auth\Access\Gate;

trait AuthorizesRequests
{
    public function authorize($ability, $arguments = [])
    {
        return app(Gate::class)->authorize($ability, $arguments);
    }

    public function authorizeForUser($user, $ability, $arguments = [])
    {
        return app(Gate::class)->forUser($user)->authorize($ability, $arguments);
    }

    public function authorizeResource($model, $parameter = null, array $options = [], $request = null)
    {
    }

    protected function resourceAbilityMap()
    {
        return [
            'index' => 'viewAny',
            'show' => 'view',
            'create' => 'create',
            'store' => 'create',
            'edit' => 'update',
            'update' => 'update',
            'destroy' => 'delete',
        ];
    }

    protected function resourceMethodsWithoutModels()
    {
        return ['index', 'create', 'store'];
    }
}
