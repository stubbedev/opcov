<?php

namespace App\Uses;

use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;

class Authenticated
{
    public function facade(): void
    {
        Auth::user()->rename('facade');
    }

    public function helper(): void
    {
        auth()->user()->rename('helper');
    }

    public function request(Request $request): void
    {
        $request->user()->rename('default');
        $request->user('admin')->rename('admin');
    }

    public function guards(): void
    {
        Auth::guard('admin')->user()->rename('admin');
        Auth::guard()->user()->rename('default');
        auth('web')->user()->rename('web');
        auth('api')->user()->rename('api');
    }

    public function own(): void
    {
        $this->guard()->user()->rename('own');
    }

    protected function guard()
    {
        return Auth::guard();
    }
}
